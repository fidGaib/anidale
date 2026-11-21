//! Сжатие видео для раздачи.
//!
//! Основной файл — AV1 (SVT-AV1, 10 бит) в mp4: при том же качестве примерно вдвое меньше H.264,
//! а для аниме с заливками и контурами выигрыш ещё больше. Кодирование долгое, поэтому идёт в фоне.
//!
//! Запасной файл — H.264 8 бит: его играет любое устройство. Если исходник и так подходящий H.264,
//! он и остаётся запасным, второй раз не кодируем.

use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::time::Duration;

use serde::Deserialize;
use tokio::io::AsyncReadExt;
use tokio::process::Command;

use crate::storage;

/// Длинная серия на слабом сервере кодируется часами; дольше — значит, что-то зависло.
pub(crate) const ENCODE_TIMEOUT: Duration = Duration::from_secs(8 * 60 * 60);
/// Исходник H.264 с битрейтом выше этого всё равно пережимаем: запасной файл тоже раздаётся по трафику.
const MAX_COMPAT_BITRATE: i64 = 8_000_000;
/// AV1 оставляем, только если он заметно меньше запасного файла, иначе хранить две копии незачем.
const MIN_SAVING: f64 = 0.9;

/// Ограничение по короткой стороне до 1080: горизонтальное — до 1080p, вертикальное — до 1080 по ширине.
const SCALE_FILTER: &str =
    "scale='if(gte(iw,ih),-2,trunc(min(1080,iw)/2)*2)':'if(gte(iw,ih),trunc(min(1080,ih)/2)*2,-2)'";

#[derive(Clone)]
pub struct Tools {
    pub ffmpeg: String,
    pub ffprobe: String,
    /// Скорость SVT-AV1: 0 — медленно и лучше всего, 13 — быстро.
    pub av1_preset: u32,
    /// Качество AV1: меньше — лучше и тяжелее. CRF 40 на серии 1080p дал VMAF 96,8 при файле на ~40% меньше H.264.
    pub av1_crf: u32,
    /// Копировать HEVC-исходник в HLS как есть (HLS_COPY=off — кодировать в AV1 и его).
    pub hls_copy: bool,
    /// Видеоядро для AV1 в HLS (HLS_GPU=amf, HLS_GPU_SLOTS серий за раз); None — только процессор (SVT-AV1).
    pub gpu: Option<std::sync::Arc<tokio::sync::Semaphore>>,
}

#[derive(Debug)]
pub enum VideoError {
    /// Файл не годится: нет видеодорожки, повреждён.
    Rejected(String),
    Failed(String),
}

impl std::fmt::Display for VideoError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            VideoError::Rejected(m) | VideoError::Failed(m) => f.write_str(m),
        }
    }
}

pub(crate) fn failed(message: impl Into<String>) -> VideoError {
    VideoError::Failed(message.into())
}

#[derive(Debug, PartialEq, Eq)]
pub struct Info {
    pub video_codec: String,
    pub pixel_format: String,
    pub audio_codec: String,
    pub bit_rate: i64,
}

#[derive(Debug, PartialEq, Eq, Clone, Copy)]
pub enum CompatPlan {
    /// Исходник годится как есть.
    Reuse,
    /// Годится, но индекс mp4 в конце: переупаковать без перекодирования.
    Faststart,
    Encode,
}

pub struct Output {
    pub compat: Option<String>,
    pub av1: Option<String>,
    pub compat_size: i64,
    /// Каталог HLS, если его просили.
    pub hls: Option<String>,
}

/// Годится ли исходник как запасной файл. Браузеры играют только 8-битный H.264 в mp4.
pub fn plan_compat(info: &Info, ext: &str, moov_at_end: bool) -> CompatPlan {
    let playable = ext == "mp4"
        && info.video_codec == "h264"
        && matches!(info.pixel_format.as_str(), "yuv420p" | "yuvj420p")
        && matches!(info.audio_codec.as_str(), "" | "aac" | "mp3");
    if !playable || info.bit_rate > MAX_COMPAT_BITRATE {
        CompatPlan::Encode
    } else if moov_at_end {
        CompatPlan::Faststart
    } else {
        CompatPlan::Reuse
    }
}

/// Индекс mp4 (moov) лежит после данных. Читаются только заголовки блоков верхнего уровня.
pub fn needs_faststart(file: &Path) -> std::io::Result<bool> {
    use std::io::{Read, Seek, SeekFrom};
    let mut f = std::fs::File::open(file)?;
    let size = f.metadata()?.len();
    let mut offset = 0u64;
    let mut header = [0u8; 16];
    while offset + 8 <= size {
        f.seek(SeekFrom::Start(offset))?;
        let n = f.read(&mut header)?;
        if n < 8 {
            return Ok(false);
        }
        let mut box_size = u64::from(u32::from_be_bytes(header[..4].try_into().unwrap()));
        match &header[4..8] {
            b"moov" => return Ok(false),
            b"mdat" => return Ok(true),
            _ => {}
        }
        match box_size {
            1 if n >= 16 => box_size = u64::from_be_bytes(header[8..16].try_into().unwrap()),
            1 | 0 => return Ok(false),
            _ => {}
        }
        if box_size < 8 {
            return Ok(false);
        }
        offset += box_size;
    }
    Ok(false)
}

/// Общие части команды: одна видеодорожка, первая аудиодорожка, без субтитров.
fn common_args(input: &Path) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    args.extend(
        [
            "-map",
            "0:v:0",
            "-map",
            "0:a:0?",
            "-sn",
            "-dn",
            "-vf",
            SCALE_FILTER,
            "-c:a",
            "aac",
            "-b:a",
            "128k",
            "-ac",
            "2",
            "-movflags",
            "+faststart",
            "-f",
            "mp4",
        ]
        .map(String::from),
    );
    args
}

pub fn av1_args(tools: &Tools, input: &Path, output: &Path) -> Vec<String> {
    let mut args = common_args(input);
    let preset = tools.av1_preset.to_string();
    let crf = tools.av1_crf.to_string();
    // 10 бит убирают «ступеньки» на градиентах; ключевой кадр раз в ~10 секунд — перемотка быстрая
    args.extend(
        [
            "-c:v",
            "libsvtav1",
            "-preset",
            &preset,
            "-crf",
            &crf,
            "-pix_fmt",
            "yuv420p10le",
            "-g",
            "240",
        ]
        .map(String::from),
    );
    args.push(output.to_string_lossy().into_owned());
    args
}

pub fn h264_args(input: &Path, output: &Path) -> Vec<String> {
    let mut args = common_args(input);
    args.extend(
        [
            "-c:v",
            "libx264",
            "-preset",
            "veryfast",
            "-crf",
            "23",
            "-pix_fmt",
            "yuv420p",
            "-profile:v",
            "high",
        ]
        .map(String::from),
    );
    args.push(output.to_string_lossy().into_owned());
    args
}

pub struct RunResult {
    pub code: Option<i32>,
    pub stdout: String,
    pub stderr: String,
}

/// Запускает программу с пониженным приоритетом. Отмена future (обрыв вызова gRPC) убивает процесс.
/// None — программы нет в системе.
pub async fn run(
    program: &str,
    args: &[String],
    timeout: Duration,
) -> Result<Option<RunResult>, VideoError> {
    let mut cmd = background(program);
    cmd.args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);
    let mut child = match cmd.spawn() {
        Ok(child) => child,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(e) => return Err(failed(format!("{program}: {e}"))),
    };
    let mut stdout = child.stdout.take().expect("stdout");
    let mut stderr = child.stderr.take().expect("stderr");
    let work = async {
        let (mut out, mut err) = (Vec::new(), Vec::new());
        let (a, b, status) = tokio::join!(
            stdout.read_to_end(&mut out),
            stderr.read_to_end(&mut err),
            child.wait()
        );
        a.and(b).map_err(|e| failed(e.to_string()))?;
        let status = status.map_err(|e| failed(e.to_string()))?;
        Ok::<_, VideoError>(RunResult {
            code: status.code(),
            stdout: String::from_utf8_lossy(&out).into_owned(),
            stderr: String::from_utf8_lossy(&err).into_owned(),
        })
    };
    match tokio::time::timeout(timeout, work).await {
        Ok(result) => result.map(Some),
        Err(_) => Err(failed(format!("{program}: не уложился в отведённое время"))),
    }
}

/// Кодирование не должно мешать сайту: процесс получает низкий приоритет.
#[cfg(windows)]
fn background(program: &str) -> Command {
    const BELOW_NORMAL_PRIORITY_CLASS: u32 = 0x0000_4000;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    let mut cmd = Command::new(program);
    cmd.creation_flags(BELOW_NORMAL_PRIORITY_CLASS | CREATE_NO_WINDOW);
    // SVT-AV1 печатает настройки в stderr при каждом запуске: оставляем только ошибки
    cmd.env("SVT_LOG", "1");
    cmd
}

#[cfg(not(windows))]
fn background(program: &str) -> Command {
    // nice есть везде, где есть ffmpeg; без него просто запустим как есть
    if std::path::Path::new("/usr/bin/nice").exists() {
        let mut cmd = Command::new("/usr/bin/nice");
        cmd.args(["-n", "10", program]).env("SVT_LOG", "1");
        cmd
    } else {
        let mut cmd = Command::new(program);
        cmd.env("SVT_LOG", "1");
        cmd
    }
}

fn tail(s: &str, lines: usize) -> String {
    let all: Vec<&str> = s.trim().lines().collect();
    all[all.len().saturating_sub(lines)..].join(" ")
}

#[derive(Deserialize)]
struct Probe {
    #[serde(default)]
    streams: Vec<ProbeStream>,
    #[serde(default)]
    format: ProbeFormat,
}

#[derive(Deserialize, Default)]
struct ProbeStream {
    #[serde(default)]
    codec_type: String,
    #[serde(default)]
    codec_name: String,
    #[serde(default)]
    pix_fmt: String,
    #[serde(default)]
    width: i32,
    #[serde(default)]
    height: i32,
    #[serde(default)]
    duration: Option<String>,
}

#[derive(Deserialize, Default)]
struct ProbeFormat {
    #[serde(default)]
    bit_rate: Option<String>,
    #[serde(default)]
    duration: Option<String>,
}

/// Что нужно сайту о загруженном видео.
#[derive(Debug, Default, PartialEq)]
pub struct Meta {
    pub duration: f64,
    pub width: i32,
    pub height: i32,
    pub video_codec: String,
    pub audio_codec: String,
    pub repacked: bool,
}

/// Параметры видео из вывода ffprobe. None — видеодорожки нет (обложка не считается).
pub fn parse_meta(json: &str) -> Option<Meta> {
    let probe: Probe = serde_json::from_str(json).ok()?;
    let video = probe.streams.iter().find(|s| {
        s.codec_type == "video" && !matches!(s.codec_name.as_str(), "mjpeg" | "png" | "bmp" | "gif")
    })?;
    let seconds = |v: &Option<String>| {
        v.as_deref()
            .and_then(|d| d.parse::<f64>().ok())
            .filter(|d| d.is_finite() && *d > 0.0)
    };
    Some(Meta {
        duration: seconds(&probe.format.duration)
            .or_else(|| seconds(&video.duration))
            .unwrap_or(0.0),
        width: video.width,
        height: video.height,
        video_codec: video.codec_name.clone(),
        audio_codec: probe
            .streams
            .iter()
            .find(|s| s.codec_type == "audio")
            .map(|a| a.codec_name.clone())
            .unwrap_or_default(),
        repacked: false,
    })
}

pub fn parse_probe(json: &str) -> Option<Info> {
    let probe: Probe = serde_json::from_str(json).ok()?;
    // Обложка тоже «видео», но из одного кадра: её не считаем
    let video = probe.streams.iter().find(|s| {
        s.codec_type == "video" && !matches!(s.codec_name.as_str(), "mjpeg" | "png" | "bmp" | "gif")
    })?;
    let audio = probe.streams.iter().find(|s| s.codec_type == "audio");
    Some(Info {
        video_codec: video.codec_name.clone(),
        pixel_format: video.pix_fmt.clone(),
        audio_codec: audio.map(|a| a.codec_name.clone()).unwrap_or_default(),
        bit_rate: probe
            .format
            .bit_rate
            .and_then(|b| b.parse().ok())
            .unwrap_or(0),
    })
}

impl Tools {
    /// Вывод ffprobe о файле (потоки и контейнер) в JSON.
    pub(crate) async fn probe_json(&self, file: &Path) -> Result<String, VideoError> {
        let args = [
            "-v",
            "error",
            "-print_format",
            "json",
            "-show_format",
            "-show_streams",
        ]
        .map(String::from)
        .into_iter()
        .chain([file.to_string_lossy().into_owned()])
        .collect::<Vec<_>>();
        let result = run(&self.ffprobe, &args, Duration::from_secs(60))
            .await?
            .ok_or_else(|| failed("ffprobe не найден"))?;
        if result.code != Some(0) {
            return Err(VideoError::Rejected(
                "Файл повреждён или это не видео".into(),
            ));
        }
        Ok(result.stdout)
    }

    async fn probe(&self, file: &Path) -> Result<Info, VideoError> {
        let json = self.probe_json(file).await?;
        parse_probe(&json).ok_or_else(|| VideoError::Rejected("В файле нет видеодорожки".into()))
    }

    pub(crate) async fn ffmpeg(
        &self,
        args: Vec<String>,
        timeout: Duration,
    ) -> Result<(), VideoError> {
        let result = run(&self.ffmpeg, &args, timeout)
            .await?
            .ok_or_else(|| failed("ffmpeg не найден"))?;
        if result.code != Some(0) {
            let reason = tail(&result.stderr, 3);
            return Err(failed(format!(
                "ffmpeg: {}",
                if reason.is_empty() {
                    format!("код {:?}", result.code)
                } else {
                    reason
                }
            )));
        }
        Ok(())
    }

    /// Проверяет загруженное видео и при необходимости переупаковывает mp4 на месте.
    /// Err(Unavailable) — ffprobe нет: сайт примет файл без проверки.
    pub async fn prepare(
        &self,
        root: &Path,
        source_key: &str,
        faststart: bool,
    ) -> Result<Meta, PrepareError> {
        let source = storage::resolve(root, source_key)
            .ok_or_else(|| PrepareError::Video(VideoError::Rejected("Недопустимый путь".into())))?;
        if !source.is_file() {
            return Err(PrepareError::Video(VideoError::Rejected(
                "Файл не найден".into(),
            )));
        }
        let args = [
            "-v",
            "error",
            "-print_format",
            "json",
            "-show_format",
            "-show_streams",
        ]
        .map(String::from)
        .into_iter()
        .chain([source.to_string_lossy().into_owned()])
        .collect::<Vec<_>>();
        let Some(result) = run(&self.ffprobe, &args, Duration::from_secs(60))
            .await
            .map_err(PrepareError::Video)?
        else {
            return Err(PrepareError::Unavailable);
        };
        if result.code != Some(0) {
            return Err(PrepareError::Video(VideoError::Rejected(
                "Файл повреждён или это не видео".into(),
            )));
        }
        let mut meta = parse_meta(&result.stdout).ok_or_else(|| {
            PrepareError::Video(VideoError::Rejected("В файле нет видеодорожки".into()))
        })?;
        let is_mp4 =
            matches!(probe_format_name(&result.stdout).as_deref(), Some(n) if n.contains("mp4"));
        if faststart
            && is_mp4
            && needs_faststart(&source).map_err(|e| PrepareError::Video(failed(e.to_string())))?
        {
            let dir = source.parent().unwrap_or(root);
            let temp = dir.join(format!(".faststart-{}.mp4", uuid::Uuid::new_v4()));
            let _cleanup = TempFiles(vec![temp.clone()]);
            let args = ["-v", "error", "-y", "-i"]
                .map(String::from)
                .into_iter()
                .chain([source.to_string_lossy().into_owned()])
                .chain(
                    [
                        "-map",
                        "0",
                        "-c",
                        "copy",
                        "-movflags",
                        "+faststart",
                        "-f",
                        "mp4",
                    ]
                    .map(String::from),
                )
                .chain([temp.to_string_lossy().into_owned()])
                .collect();
            match self.ffmpeg(args, Duration::from_secs(30 * 60)).await {
                Ok(()) => {
                    std::fs::rename(&temp, &source)
                        .map_err(|e| PrepareError::Video(failed(e.to_string())))?;
                    meta.repacked = true;
                }
                Err(VideoError::Failed(m)) if m.contains("не найден") => {}
                Err(_) => {
                    return Err(PrepareError::Video(VideoError::Rejected(
                        "Не удалось подготовить видео к воспроизведению".into(),
                    )))
                }
            }
        }
        Ok(meta)
    }

    /// Каких кодеров не хватает; None — самого ffmpeg нет.
    pub async fn missing_encoders(&self) -> Option<Vec<String>> {
        let args = ["-hide_banner", "-encoders"].map(String::from);
        let result = run(&self.ffmpeg, &args, Duration::from_secs(30))
            .await
            .ok()??;
        let missing = ["libsvtav1", "libx264", "aac"]
            .into_iter()
            .filter(|name| !result.stdout.split_whitespace().any(|word| word == *name))
            .map(String::from)
            .collect();
        Some(missing)
    }

    /// AV1 и, если нужно, совместимая копия для одного файла. Результат лежит рядом с исходником
    /// под новым именем: ключ меняется, и CDN может кэшировать файлы навсегда.
    /// Пишет во временные файлы и переименовывает только готовые: оборванное сжатие не оставит битых видео.
    ///
    /// С `hls_dir` вместо отдельного файла AV1 нарезается HLS (AV1 живёт в нём), запасной H.264 остаётся.
    pub async fn transcode(
        &self,
        root: &Path,
        source_key: &str,
        hls_dir: Option<&str>,
        user_video: bool,
    ) -> Result<Output, VideoError> {
        let source = storage::resolve(root, source_key)
            .ok_or_else(|| VideoError::Rejected("Недопустимый путь".into()))?;
        if !source.is_file() {
            return Err(VideoError::Rejected("Исходник не найден".into()));
        }
        let info = self.probe(&source).await?;
        let ext = source
            .extension()
            .map(|e| e.to_string_lossy().to_lowercase())
            .unwrap_or_default();
        let moov_at_end =
            ext == "mp4" && needs_faststart(&source).map_err(|e| failed(e.to_string()))?;
        let plan = plan_compat(&info, &ext, moov_at_end);

        let dir = source.parent().unwrap_or(root).to_path_buf();
        let base = dir.join(uuid::Uuid::new_v4().to_string());
        let temp =
            |suffix: &str| dir.join(format!(".transcode-{}-{suffix}.mp4", uuid::Uuid::new_v4()));
        let av1_temp = temp("av1");
        let compat_temp = (plan != CompatPlan::Reuse).then(|| temp("h264"));
        let _cleanup = TempFiles(
            vec![av1_temp.clone()]
                .into_iter()
                .chain(compat_temp.clone())
                .collect(),
        );

        match (&compat_temp, plan) {
            // У серии с HLS отдельный файл не нужен: плеер берёт плейлист, а файлом серии становится master.m3u8.
            // Видео пользователя оставляет запасной H.264: браузер без AV1 играет его
            (Some(_), _) if hls_dir.is_some() && !user_video => {}
            (Some(out), CompatPlan::Encode) => {
                self.ffmpeg(h264_args(&source, out), ENCODE_TIMEOUT).await?
            }
            (Some(out), CompatPlan::Faststart) => {
                let args = ["-v", "error", "-y", "-i"]
                    .map(String::from)
                    .into_iter()
                    .chain([source.to_string_lossy().into_owned()])
                    .chain(
                        [
                            "-map",
                            "0",
                            "-c",
                            "copy",
                            "-movflags",
                            "+faststart",
                            "-f",
                            "mp4",
                        ]
                        .map(String::from),
                    )
                    .chain([out.to_string_lossy().into_owned()])
                    .collect();
                self.ffmpeg(args, Duration::from_secs(30 * 60)).await?
            }
            _ => {}
        }
        let hls = match hls_dir {
            Some(dir) => {
                let packaged = self.package_hls(root, &source, dir, !user_video).await?;
                Some(packaged.key)
            }
            None => {
                self.ffmpeg(av1_args(self, &source, &av1_temp), ENCODE_TIMEOUT)
                    .await?;
                None
            }
        };

        let size = |p: &Path| {
            std::fs::metadata(p)
                .map(|m| m.len() as i64)
                .map_err(|e| failed(e.to_string()))
        };
        // С HLS временного файла нет — размер берём у исходника (для серий он не используется)
        let compat_size = size(compat_temp.as_deref().filter(|p| p.exists()).unwrap_or(&source))?;
        let keep_av1 = hls.is_none() && (size(&av1_temp)? as f64) < compat_size as f64 * MIN_SAVING;

        let mut output = Output {
            compat: None,
            av1: None,
            compat_size,
            hls,
        };
        if let Some(key) = output.hls.as_ref().filter(|_| !user_video) {
            // Исходник серии больше не нужен: всё есть в HLS, файлом серии становится её плейлист
            output.compat = Some(format!("{key}/master.m3u8"));
        } else if let Some(temp) = &compat_temp {
            let target = with_suffix(&base, "-h264.mp4");
            std::fs::rename(temp, &target).map_err(|e| failed(e.to_string()))?;
            output.compat = Some(storage::key(root, &target));
        }
        if keep_av1 {
            let target = with_suffix(&base, "-av1.mp4");
            std::fs::rename(&av1_temp, &target).map_err(|e| failed(e.to_string()))?;
            output.av1 = Some(storage::key(root, &target));
        }
        Ok(output)
    }
}

/// Ошибка подготовки: сам файл не годится, или ffprobe нет (проверку можно пропустить).
#[derive(Debug)]
pub enum PrepareError {
    Video(VideoError),
    Unavailable,
}

/// Имя контейнера из вывода ffprobe ("mov,mp4,m4a,3gp,3g2,mj2", "matroska,webm").
fn probe_format_name(json: &str) -> Option<String> {
    #[derive(Deserialize)]
    struct P {
        format: F,
    }
    #[derive(Deserialize)]
    struct F {
        #[serde(default)]
        format_name: String,
    }
    serde_json::from_str::<P>(json)
        .ok()
        .map(|p| p.format.format_name)
}

fn with_suffix(base: &Path, suffix: &str) -> PathBuf {
    let mut s = base.as_os_str().to_owned();
    s.push(suffix);
    PathBuf::from(s)
}

/// Удаляет временные файлы при любом исходе, в том числе при отмене вызова.
struct TempFiles(Vec<PathBuf>);

impl Drop for TempFiles {
    fn drop(&mut self) {
        for file in &self.0 {
            let _ = std::fs::remove_file(file);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn info(codec: &str, pix: &str, audio: &str, bit_rate: i64) -> Info {
        Info {
            video_codec: codec.into(),
            pixel_format: pix.into(),
            audio_codec: audio.into(),
            bit_rate,
        }
    }

    #[test]
    fn parses_upload_meta() {
        let json = r#"{"streams":[{"codec_type":"video","codec_name":"mjpeg","width":10,"height":10},
            {"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"duration":"1439.9"},
            {"codec_type":"audio","codec_name":"aac"}],"format":{"duration":"1440.04","format_name":"mov,mp4"}}"#;
        let meta = parse_meta(json).unwrap();
        assert_eq!((meta.width, meta.height), (1920, 1080));
        assert_eq!(meta.video_codec, "h264");
        assert_eq!(meta.audio_codec, "aac");
        assert!((meta.duration - 1440.04).abs() < 1e-9);
        assert_eq!(probe_format_name(json).as_deref(), Some("mov,mp4"));
        assert!(parse_meta(r#"{"streams":[{"codec_type":"audio","codec_name":"aac"}]}"#).is_none());
    }

    #[test]
    fn plans_compat_copy() {
        assert_eq!(
            plan_compat(&info("h264", "yuv420p", "aac", 3_000_000), "mp4", false),
            CompatPlan::Reuse
        );
        assert_eq!(
            plan_compat(&info("h264", "yuv420p", "", 3_000_000), "mp4", true),
            CompatPlan::Faststart
        );
        assert_eq!(
            plan_compat(&info("h264", "yuv420p10le", "aac", 1), "mp4", false),
            CompatPlan::Encode
        );
        assert_eq!(
            plan_compat(&info("hevc", "yuv420p", "aac", 1), "mp4", false),
            CompatPlan::Encode
        );
        assert_eq!(
            plan_compat(&info("h264", "yuv420p", "aac", 1), "mkv", false),
            CompatPlan::Encode
        );
        assert_eq!(
            plan_compat(&info("h264", "yuv420p", "opus", 1), "mp4", false),
            CompatPlan::Encode
        );
        assert_eq!(
            plan_compat(&info("h264", "yuv420p", "aac", 9_000_000), "mp4", false),
            CompatPlan::Encode
        );
    }

    #[test]
    fn parses_probe_skipping_cover_art() {
        let json = r#"{"streams":[{"codec_type":"video","codec_name":"mjpeg"},{"codec_type":"video","codec_name":"h264","pix_fmt":"yuv420p"},{"codec_type":"audio","codec_name":"aac"}],"format":{"bit_rate":"1234"}}"#;
        assert_eq!(
            parse_probe(json),
            Some(info("h264", "yuv420p", "aac", 1234))
        );
        assert_eq!(
            parse_probe(r#"{"streams":[{"codec_type":"audio","codec_name":"aac"}]}"#),
            None
        );
    }

    #[test]
    fn detects_moov_position() {
        let dir = std::env::temp_dir();
        let write = |boxes: &[&[u8; 4]]| {
            let path = dir.join(format!("moov-{}.mp4", uuid::Uuid::new_v4()));
            let mut data = Vec::new();
            for name in boxes {
                data.extend_from_slice(&16u32.to_be_bytes());
                data.extend_from_slice(*name);
                data.extend_from_slice(&[0; 8]);
            }
            std::fs::write(&path, data).unwrap();
            path
        };
        let end = write(&[b"ftyp", b"mdat", b"moov"]);
        let start = write(&[b"ftyp", b"moov", b"mdat"]);
        assert!(needs_faststart(&end).unwrap());
        assert!(!needs_faststart(&start).unwrap());
        let _ = std::fs::remove_file(end);
        let _ = std::fs::remove_file(start);
    }
}
