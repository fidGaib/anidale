//! HLS для серий — только для современных браузеров, без H.264.
//!
//! Исходник в HEVC копируется как есть (1080p без перекодирования) — hevc.m3u8: его играют Chrome и Edge
//! с аппаратным декодером, Safari, большинство Android. Браузерам без HEVC (Firefox, Chrome на Linux) —
//! av1.m3u8 с одной ступенью AV1 480p, закодированной на видеоядре: она легче копии.
//! Исходник не в HEVC (например, H.264 10 бит, который браузеры не играют) кодируется в AV1-лестницу
//! 1080/720/480 не выше исходника, и все плейлисты показывают её.
//! master.m3u8 — копия av1.m3u8: это файл серии, по нему ищутся опенинги.
//!
//! Сегменты fMP4 по 4 секунды; у ступеней AV1 ключевые кадры на границах сегментов, поэтому плеер
//! переключается между ними без рывков. Озвучки и субтитры общие для всех.
//!
//! Каждая ступень — один файл media.m4s (заголовок и все сегменты подряд), плейлист указывает в нём
//! диапазоны байтов (EXT-X-BYTERANGE). Так на серию выходит десяток файлов, а не тысячи кусочков:
//! бакет, копирование и удаление работают с файлами, а плеер всё равно берёт видео по 4 секунды.
//!
//! Раскладка: <hls_dir>/<uuid>/{hevc.m3u8, av1.m3u8, master.m3u8, src/…, a480/…, a0/…, s0/…},
//! в каталоге ступени — index.m3u8 и media.m4s.

use std::fmt::Write as _;
use std::path::{Path, PathBuf};

use serde::Deserialize;

use crate::storage;
use crate::video::{failed, Tools, VideoError, ENCODE_TIMEOUT};

/// Длина сегмента, секунд. Короче — быстрее старт и переключение, длиннее — меньше запросов.
const SEGMENT: u32 = 4;
/// Файл ступени: заголовок fMP4 и все её сегменты подряд.
const MEDIA_FILE: &str = "media.m4s";

const AV1_LADDER: [u32; 3] = [1080, 720, 480];
/// Ступень AV1 рядом с копией HEVC — только для браузеров без HEVC.
const COPY_COMPANION: u32 = 480;

/// Высоты ступеней AV1 для исходника с короткой стороной `short`. С копией исходника — одна 480p
/// (не выше исходника); без копии — 1080/720/480 не выше исходника, а если он меньше всех — одна его размера.
pub fn ladder(short: u32, copy: bool) -> Vec<u32> {
    let short = short.max(2) / 2 * 2;
    if copy {
        return vec![COPY_COMPANION.min(short)];
    }
    let list: Vec<u32> = AV1_LADDER.iter().copied().filter(|h| *h <= short).collect();
    if list.is_empty() {
        vec![short]
    } else {
        list
    }
}

fn rung_name(height: u32) -> String {
    format!("a{height}")
}

/// Битрейт AV1 на видеоядре по ступени: цель и потолок, кбит/с (у SVT-AV1 потолок вдвое выше — mbr).
/// 480p при 500/750 на динамичных сценах рассыпалась на блоки: кодер AMD упирался в потолок.
fn av1_rate(height: u32) -> (u32, u32) {
    match height {
        h if h >= 1080 => (2000, 3000),
        h if h >= 720 => (1100, 1800),
        _ => (800, 1300),
    }
}

#[derive(Deserialize)]
struct Probe {
    #[serde(default)]
    streams: Vec<Stream>,
    format: Option<ProbeFormat>,
}

#[derive(Deserialize)]
struct ProbeFormat {
    duration: Option<String>,
}

#[derive(Deserialize)]
struct Stream {
    #[serde(default)]
    codec_type: String,
    #[serde(default)]
    codec_name: String,
    #[serde(default)]
    profile: String,
    #[serde(default)]
    pix_fmt: String,
    width: Option<u32>,
    height: Option<u32>,
    #[serde(default)]
    avg_frame_rate: String,
    #[serde(default)]
    r_frame_rate: String,
    #[serde(default)]
    tags: Tags,
}

#[derive(Deserialize, Default)]
struct Tags {
    #[serde(default, alias = "LANGUAGE")]
    language: String,
    #[serde(default, alias = "TITLE")]
    title: String,
}

/// Дорожка звука или субтитров: номер среди дорожек своего типа (для -map 0:a:N / 0:s:N), язык и название.
#[derive(Debug, Clone, PartialEq)]
pub struct Track {
    pub index: usize,
    pub language: String,
    pub title: String,
}

/// Субтитры, которые можно перевести в WebVTT. Картиночные (PGS, VobSub) пропускаем.
const TEXT_SUBTITLES: [&str; 6] = ["ass", "ssa", "subrip", "mov_text", "webvtt", "text"];

#[derive(Debug, PartialEq)]
pub struct SourceInfo {
    pub short: u32,
    /// Размер кадра: для масштабирования на видеоядре нужны точные ширина и высота ступени.
    pub width: u32,
    pub height: u32,
    pub fps: f64,
    /// HEVC Main или Main 10 в 4:2:0 — такой исходник браузеры с HEVC играют без перекодирования.
    pub hevc: bool,
    pub audio: Vec<Track>,
    pub subtitles: Vec<Track>,
    pub duration: f64,
}

/// ISO 639-2 из mkv в двухбуквенный код для плейлиста (так его понимают браузеры).
fn short_language(code: &str) -> String {
    match code.to_lowercase().as_str() {
        "rus" | "ru" => "ru".into(),
        "jpn" | "ja" => "ja".into(),
        "eng" | "en" => "en".into(),
        "ukr" | "uk" => "uk".into(),
        "chi" | "zho" | "zh" => "zh".into(),
        "kor" | "ko" => "ko".into(),
        "" | "und" => String::new(),
        other => other.into(),
    }
}

fn language_name(code: &str) -> &'static str {
    match code {
        "ru" => "Русский",
        "ja" => "Японский",
        "en" => "Английский",
        "uk" => "Украинский",
        "zh" => "Китайский",
        "ko" => "Корейский",
        _ => "",
    }
}

/// Надписи — перевод вывесок и титров для озвучки; включаются сами вместе с русским звуком.
fn is_signs(title: &str) -> bool {
    let t = title.to_lowercase();
    t.contains("надпис") || t.contains("sign") || t.contains("forced")
}

fn ratio(s: &str) -> Option<f64> {
    let (a, b) = s.split_once('/')?;
    let (a, b): (f64, f64) = (a.parse().ok()?, b.parse().ok()?);
    (a > 0.0 && b > 0.0).then(|| a / b)
}

pub fn parse_source(json: &str) -> Option<SourceInfo> {
    let probe: Probe = serde_json::from_str(json).ok()?;
    let video = probe.streams.iter().find(|s| {
        s.codec_type == "video" && !matches!(s.codec_name.as_str(), "mjpeg" | "png" | "bmp" | "gif")
    })?;
    let (w, h) = (video.width?, video.height?);
    // avg_frame_rate честнее для переменной частоты; r_frame_rate — запасной вариант
    let fps = ratio(&video.avg_frame_rate)
        .or_else(|| ratio(&video.r_frame_rate))
        .filter(|f| (1.0..=240.0).contains(f))
        .unwrap_or(24.0);
    let tracks = |kind: &str, keep: &dyn Fn(&Stream) -> bool| -> Vec<Track> {
        probe
            .streams
            .iter()
            .filter(|s| s.codec_type == kind)
            .enumerate()
            .filter(|(_, s)| keep(s))
            .map(|(index, s)| Track {
                index,
                language: short_language(&s.tags.language),
                title: s.tags.title.trim().to_string(),
            })
            .collect()
    };
    Some(SourceInfo {
        short: w.min(h),
        width: w,
        height: h,
        fps,
        hevc: video.codec_name == "hevc"
            && matches!(video.profile.as_str(), "Main" | "Main 10")
            && matches!(video.pix_fmt.as_str(), "yuv420p" | "yuv420p10le"),
        audio: tracks("audio", &|_| true),
        subtitles: tracks("subtitle", &|s| TEXT_SUBTITLES.contains(&s.codec_name.as_str())),
        duration: probe
            .format
            .and_then(|f| f.duration)
            .and_then(|d| d.parse().ok())
            .unwrap_or(0.0),
    })
}

/// Название дорожки для меню плеера: своё название, иначе язык, иначе номер. Повторы нумеруются.
fn track_names(tracks: &[Track], fallback: &str) -> Vec<String> {
    let mut names: Vec<String> = Vec::new();
    for (i, t) in tracks.iter().enumerate() {
        let lang = language_name(&t.language);
        let base = match (t.title.is_empty(), lang.is_empty()) {
            (false, true) => t.title.clone(),
            (false, false) => format!("{lang} — {}", t.title),
            (true, false) => lang.to_string(),
            (true, true) => format!("{fallback} {}", i + 1),
        }
        .replace('"', "'");
        let mut name = base.clone();
        let mut n = 2;
        while names.contains(&name) {
            name = format!("{base} {n}");
            n += 1;
        }
        names.push(name);
    }
    names
}

/// Какая озвучка по умолчанию: русская, если есть, иначе первая.
fn default_audio(tracks: &[Track]) -> usize {
    tracks.iter().position(|t| t.language == "ru").unwrap_or(0)
}

fn hls_tail(out: &Path) -> Vec<String> {
    let mut args: Vec<String> = [
        "-f",
        "hls",
        "-hls_time",
        &SEGMENT.to_string(),
        "-hls_playlist_type",
        "vod",
        "-hls_segment_type",
        "fmp4",
        // Один файл на ступень: заголовок и сегменты подряд, в плейлисте — диапазоны байтов
        "-hls_flags",
        "single_file",
        "-hls_segment_filename",
    ]
    .map(String::from)
    .to_vec();
    // Путь с прямыми слешами: с обратными слешами Windows ffmpeg путается в каталогах
    args.push(slashes(&out.join(MEDIA_FILE)));
    args.push(slashes(&out.join("index.m3u8")));
    args
}

fn slashes(path: &Path) -> String {
    path.to_string_lossy().replace('\\', "/")
}

/// Запасной путь без видеоядра: ступень AV1 на процессоре (SVT-AV1). Медленно, но работает везде.
pub fn av1_cpu_args(tools: &Tools, input: &Path, out: &Path, h: u32, fps: f64) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    args.extend(["-map", "0:v:0", "-an", "-sn", "-dn", "-vf"].map(String::from));
    // Короткая сторона — h: горизонтальное видео по высоте, вертикальное по ширине
    args.push(format!(
        "scale='if(gte(iw,ih),-2,{h})':'if(gte(iw,ih),{h},-2)'"
    ));
    let gop = ((fps * f64::from(SEGMENT)).round() as u32).max(1);
    args.extend([
        "-c:v".into(),
        "libsvtav1".into(),
        "-preset".into(),
        tools.av1_preset.to_string(),
        "-crf".into(),
        tools.av1_crf.to_string(),
        "-pix_fmt".into(),
        "yuv420p10le".into(),
        // Ключевой кадр ровно раз в сегмент, закрытая группа: каждый сегмент декодируется сам по себе
        "-g".into(),
        gop.to_string(),
        // mbr — потолок битрейта при CRF: динамичная сцена не раздувает сегмент так, что плеер не успеет его скачать
        "-svtav1-params".into(),
        format!("irefresh-type=2:scd=0:mbr={}", av1_rate(h).1 * 2),
    ]);
    args.extend(hls_tail(out));
    args
}

/// Размер ступени с короткой стороной h при исходнике w×hh: чётные стороны, пропорции сохраняются.
pub fn rung_size(w: u32, hh: u32, h: u32) -> (u32, u32) {
    let even = |v: f64| ((v / 2.0).round() as u32 * 2).max(2);
    if w >= hh {
        (even(f64::from(w) * f64::from(h) / f64::from(hh)), h)
    } else {
        (h, even(f64::from(hh) * f64::from(h) / f64::from(w)))
    }
}

/// Размер кадра для av1_amf. Кодер AMD выравнивает ширину по 64, высоту по 16 и не обрезает выравнивание:
/// 854×480 выходит шириной 896 с чёрно-зелёной полосой справа, 1080 строк — 1082 с мусором внизу.
/// Поэтому стороны сразу кратны 64 и 16 (вниз, без увеличения): 832×464, 1920×1072, 1280×720.
/// Пропорции искажаются меньше чем на 1 %, на глаз незаметно.
pub fn amf_size(w: u32, h: u32) -> (u32, u32) {
    let down = |v: u32, step: u32| (v / step * step).max(step);
    let aw = down(w, 64);
    let ah = down((f64::from(h) * f64::from(aw) / f64::from(w)).round() as u32, 16);
    (aw, ah)
}

/// Все ступени AV1 одним проходом: декодирование и масштабирование (бикубическое) — на процессоре,
/// кодирование — на видеоядре AMD (av1_amf). Целиком на видеоядре (-hwaccel amf + vpp_amf) нельзя:
/// из 10-битного HEVC оно выдаёт испорченные кадры — белые, с выбитыми цветами.
/// Минута 1080p HEVC в AV1 480p — около 3 с.
pub fn av1_ladder_args_amf(input: &Path, outs: &[(PathBuf, u32)], size: (u32, u32), fps: f64) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    let n = outs.len();
    let mut graph = format!(
        "[0:v:0]split={n}{}",
        (0..n).map(|i| format!("[s{i}]")).collect::<String>()
    );
    for (i, (_, h)) in outs.iter().enumerate() {
        let (w, hh) = rung_size(size.0, size.1, *h);
        let (w, hh) = amf_size(w, hh);
        let _ = write!(graph, ";[s{i}]scale={w}:{hh}:flags=bicubic,format=nv12[v{i}]");
    }
    args.extend(["-filter_complex".to_string(), graph]);
    let gop = ((fps * f64::from(SEGMENT)).round() as u32).max(1);
    for (i, (out, h)) in outs.iter().enumerate() {
        let (target, maxrate) = av1_rate(*h);
        args.extend(["-map".to_string(), format!("[v{i}]")]);
        args.extend([
            "-c:v".into(),
            "av1_amf".into(),
            "-quality".into(),
            "quality".into(),
            "-rc".into(),
            "vbr_peak".into(),
            "-b:v".into(),
            format!("{target}k"),
            "-maxrate".into(),
            format!("{maxrate}k"),
            "-bufsize".into(),
            format!("{}k", maxrate * 2),
            // Ключевой кадр на каждой границе сегмента у всех ступеней: плеер переключается без рывков
            "-g".into(),
            gop.to_string(),
            "-forced_idr".into(),
            "1".into(),
            "-force_key_frames".into(),
            format!("expr:gte(t,n_forced*{SEGMENT})"),
        ]);
        args.extend(hls_tail(out));
    }
    args
}

/// Видео исходника в HLS без перекодирования. Сегменты режутся по его ключевым кадрам,
/// поэтому выходят неровными (у рипов кадры бывают и через 10 с) — плееру это не мешает.
/// Метка hvc1 нужна Safari и Chrome: с hev1 они HEVC в fMP4 не играют.
pub fn copy_args(input: &Path, out: &Path) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    args.extend(["-map", "0:v:0", "-an", "-sn", "-dn", "-c:v", "copy", "-tag:v", "hvc1"].map(String::from));
    args.extend(hls_tail(out));
    args
}

pub fn audio_args(input: &Path, out: &Path, track: usize) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    args.extend(["-map".to_string(), format!("0:a:{track}")]);
    args.extend(
        ["-vn", "-sn", "-dn", "-c:a", "aac", "-b:a", "128k", "-ac", "2"].map(String::from),
    );
    args.extend(hls_tail(out));
    args
}

/// Текстовые субтитры в WebVTT: оформление ASS теряется, текст и время остаются.
pub fn subtitle_args(input: &Path, out: &Path, track: usize) -> Vec<String> {
    let mut args: Vec<String> = ["-v", "error", "-y", "-i"].map(String::from).to_vec();
    args.push(input.to_string_lossy().into_owned());
    args.extend(["-map".to_string(), format!("0:s:{track}")]);
    args.extend(["-vn", "-an", "-dn", "-c:s", "webvtt", "-f", "webvtt"].map(String::from));
    args.push(slashes(&out.join("sub.vtt")));
    args
}

/// Плейлист субтитров: один файл WebVTT на всю серию.
/// Векторный рисунок ASS (\p1): «m 0 0 l 100 0 b …» — команды и координаты, а не текст.
fn is_drawing(line: &str) -> bool {
    let mut plain = String::new();
    let mut in_tag = false;
    for c in line.chars() {
        match c {
            '<' => in_tag = true,
            '>' => in_tag = false,
            _ if !in_tag => plain.push(c),
            _ => {}
        }
    }
    let command = |t: &str| matches!(t, "m" | "n" | "l" | "b" | "s" | "p" | "c");
    let tokens: Vec<&str> = plain.split_whitespace().collect();
    tokens.len() >= 3
        && tokens.iter().any(|t| command(t))
        && tokens.iter().all(|t| command(t) || t.parse::<f64>().is_ok())
}

/// ffmpeg переносит рисунки ASS в WebVTT как текст, и плеер показывает строки координат.
/// Убираем такие строки, а реплику, в которой ничего не осталось, — целиком.
pub fn clean_vtt(vtt: &str) -> String {
    let mut blocks = Vec::new();
    for block in vtt.replace("
", "
").split("

") {
        let lines: Vec<&str> = block.lines().collect();
        match lines.iter().position(|l| l.contains("-->")) {
            None => blocks.push(block.trim_end().to_string()),
            Some(i) => {
                let text: Vec<&str> = lines[i + 1..].iter().copied().filter(|l| !is_drawing(l)).collect();
                if text.iter().all(|l| l.trim().is_empty()) {
                    continue;
                }
                let mut kept = lines[..=i].to_vec();
                kept.extend(text);
                blocks.push(kept.join("
"));
            }
        }
    }
    blocks.retain(|b| !b.is_empty());
    blocks.join("

") + "
"
}

pub fn subtitle_playlist(duration: f64) -> String {
    let d = duration.max(1.0);
    format!(
        "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:{}\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:{d:.3},\nsub.vtt\n#EXT-X-ENDLIST\n",
        d.ceil() as u64
    )
}

/// Звук для плейлиста верхнего уровня.
pub struct AudioRendition {
    pub dir: String,
    pub name: String,
    pub language: String,
    pub default: bool,
    pub rate: Rate,
}

/// Субтитры для плейлиста верхнего уровня.
pub struct SubtitleRendition {
    pub dir: String,
    pub name: String,
    pub language: String,
    pub default: bool,
}

/// Строка CODECS для плейлиста из init.mp4: avc1.PPCCLL из avcC, av01.P.LLT.DD из av1C.
pub fn codec_string(init: &[u8]) -> Option<String> {
    let find = |tag: &[u8]| init.windows(4).position(|w| w == tag).map(|i| i + 4);
    if let Some(i) = find(b"avcC") {
        let b = init.get(i..i + 4)?;
        return Some(format!("avc1.{:02x}{:02x}{:02x}", b[1], b[2], b[3]));
    }
    // hvcC: hvc1.<профиль>.<совместимость наоборот>.<ярус><уровень>.<ограничения>, как в ISO/IEC 14496-15
    if let Some(i) = find(b"hvcC") {
        let b = init.get(i..i + 13)?;
        let space = ["", "A", "B", "C"][usize::from(b[1] >> 6)];
        let tier = if b[1] & 0x20 != 0 { 'H' } else { 'L' };
        let compat = u32::from_be_bytes([b[2], b[3], b[4], b[5]]).reverse_bits();
        let mut s = format!("hvc1.{space}{}.{compat:X}.{tier}{}", b[1] & 0x1f, b[12]);
        let constraints = &b[6..12];
        let used = constraints.iter().rposition(|&c| c != 0).map_or(0, |p| p + 1);
        for c in &constraints[..used] {
            let _ = write!(s, ".{c:X}");
        }
        return Some(s);
    }
    if let Some(i) = find(b"av1C") {
        let b = init.get(i..i + 3)?;
        let profile = b[1] >> 5;
        let level = b[1] & 0x1f;
        let tier = if b[2] & 0x80 != 0 { 'H' } else { 'M' };
        let depth = match (b[2] & 0x40 != 0, b[2] & 0x20 != 0) {
            (true, true) => 12,
            (true, false) => 10,
            _ => 8,
        };
        return Some(format!("av01.{profile}.{level:02}{tier}.{depth:02}"));
    }
    None
}

/// Битрейт плейлиста по сегментам: пиковый (для BANDWIDTH) и средний, бит/с.
#[derive(Debug, Default, Clone, Copy, PartialEq)]
pub struct Rate {
    pub peak: u64,
    pub average: u64,
}

pub fn playlist_rate(playlist: &str, size_of: impl Fn(&str) -> Option<u64>) -> Option<Rate> {
    let (mut total_bytes, mut total_secs, mut peak) = (0u64, 0f64, 0f64);
    let mut duration: Option<f64> = None;
    // Сегмент внутри общего файла: #EXT-X-BYTERANGE:<длина>[@<смещение>] перед именем файла
    let mut range: Option<u64> = None;
    for line in playlist.lines().map(str::trim) {
        if let Some(rest) = line.strip_prefix("#EXTINF:") {
            duration = rest.split(',').next().and_then(|d| d.parse().ok());
        } else if let Some(rest) = line.strip_prefix("#EXT-X-BYTERANGE:") {
            range = rest.split('@').next().and_then(|n| n.trim().parse().ok());
        } else if !line.is_empty() && !line.starts_with('#') {
            let secs = duration.take()?;
            let bytes = match range.take() {
                Some(len) => len,
                None => size_of(line)?,
            };
            total_bytes += bytes;
            total_secs += secs;
            // Короткий последний сегмент не должен завышать пик
            if secs >= 1.0 {
                peak = peak.max(bytes as f64 * 8.0 / secs);
            }
        }
    }
    if total_secs <= 0.0 {
        return None;
    }
    let average = (total_bytes as f64 * 8.0 / total_secs) as u64;
    Some(Rate {
        peak: (peak as u64).max(average),
        average,
    })
}

#[derive(Clone)]
pub struct Variant {
    pub name: String,
    pub width: u32,
    pub height: u32,
    pub codecs: String,
    pub rate: Rate,
}

const AUDIO_CODEC: &str = "mp4a.40.2";

fn yes(v: bool) -> &'static str {
    if v {
        "YES"
    } else {
        "NO"
    }
}

/// Плейлист верхнего уровня: варианты по возрастанию битрейта, озвучки и субтитры — общие на всех.
pub fn master_playlist(
    variants: &[Variant],
    audio: &[AudioRendition],
    subtitles: &[SubtitleRendition],
) -> String {
    let mut out = String::from("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n");
    for a in audio {
        let lang = if a.language.is_empty() {
            String::new()
        } else {
            format!(",LANGUAGE=\"{}\"", a.language)
        };
        let _ = writeln!(
            out,
            "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"{}\"{lang},DEFAULT={},AUTOSELECT=YES,URI=\"{}/index.m3u8\"",
            a.name,
            yes(a.default),
            a.dir
        );
    }
    for s in subtitles {
        let lang = if s.language.is_empty() {
            String::new()
        } else {
            format!(",LANGUAGE=\"{}\"", s.language)
        };
        let _ = writeln!(
            out,
            "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"{}\"{lang},DEFAULT={},AUTOSELECT={},URI=\"{}/index.m3u8\"",
            s.name,
            yes(s.default),
            yes(s.default),
            s.dir
        );
    }
    // Для BANDWIDTH берём самую тяжёлую озвучку: плеер может выбрать любую
    let audio_rate = audio
        .iter()
        .map(|a| a.rate)
        .max_by_key(|r| r.peak)
        .unwrap_or_default();
    let mut sorted: Vec<&Variant> = variants.iter().collect();
    sorted.sort_by_key(|v| v.rate.peak);
    for v in sorted {
        let codecs = if audio.is_empty() {
            v.codecs.clone()
        } else {
            format!("{},{AUDIO_CODEC}", v.codecs)
        };
        let groups = format!(
            "{}{}",
            if audio.is_empty() { "" } else { ",AUDIO=\"aud\"" },
            if subtitles.is_empty() { "" } else { ",SUBTITLES=\"subs\"" }
        );
        let _ = write!(
            out,
            "#EXT-X-STREAM-INF:BANDWIDTH={},AVERAGE-BANDWIDTH={},RESOLUTION={}x{},CODECS=\"{codecs}\"{groups}\n{}/index.m3u8\n",
            v.rate.peak + audio_rate.peak,
            v.rate.average + audio_rate.average,
            v.width,
            v.height,
            v.name,
        );
    }
    out
}

#[derive(Deserialize)]
struct SizeProbe {
    #[serde(default)]
    streams: Vec<SizeStream>,
}

#[derive(Deserialize)]
struct SizeStream {
    width: Option<u32>,
    height: Option<u32>,
}

/// Готовый HLS: путь каталога в хранилище.
pub struct Packaged {
    pub key: String,
}

/// Удаляет недоделанный каталог при любом исходе, в том числе при отмене вызова.
struct TempDir(PathBuf);

impl Drop for TempDir {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn io(e: std::io::Error) -> VideoError {
    failed(e.to_string())
}

impl Tools {
    /// Нарезает исходник в HLS в каталоге `hls_dir` хранилища ("anime/hls/").
    /// Пишет во временный каталог и переименовывает готовый: оборванная нарезка не оставит полуготовых плейлистов.
    /// Возвращает путь каталога относительно хранилища ("anime/hls/<uuid>").
    pub async fn package_hls(
        &self,
        root: &Path,
        source: &Path,
        hls_dir: &str,
        allow_copy: bool,
    ) -> Result<Packaged, VideoError> {
        let parent = storage::resolve(root, hls_dir)
            .ok_or_else(|| VideoError::Rejected("Недопустимый каталог HLS".into()))?;
        std::fs::create_dir_all(&parent).map_err(io)?;
        let id = uuid::Uuid::new_v4().to_string();
        let temp = parent.join(format!(".hls-{id}"));
        let target = parent.join(&id);
        let guard = TempDir(temp.clone());

        let json = self.probe_json(source).await?;
        let src = parse_source(&json)
            .ok_or_else(|| VideoError::Rejected("В файле нет видеодорожки".into()))?;

        // HEVC-исходник копируется как есть; AV1 — для браузеров без HEVC (или вся лестница, если исходник не HEVC)
        // У видео пользователей копии нет: нужна вся лестница, чтобы было из чего выбирать качество
        let copy = allow_copy && self.hls_copy && src.hevc;
        let outs: Vec<(PathBuf, u32)> = ladder(src.short, copy)
            .into_iter()
            .map(|h| (temp.join(rung_name(h)), h))
            .collect();
        self.encode_av1(source, &outs, &src).await?;
        let mut variants = Vec::new();
        for (out, h) in &outs {
            variants.push(self.variant(out, rung_name(*h)).await?);
        }
        // Копия исходника — отдельный плейлист hevc.m3u8. Не вышло — серия остаётся только в AV1
        let mut hevc = None;
        if copy {
            let out = temp.join("src");
            std::fs::create_dir_all(&out).map_err(io)?;
            match self.ffmpeg(copy_args(source, &out), ENCODE_TIMEOUT).await {
                Ok(()) => hevc = Some(self.variant(&out, "src".into()).await?),
                Err(e) => eprintln!("копия HEVC не получилась, только AV1: {e}"),
            }
        }
        // Каждая озвучка — свой аудиоплейлист: a0, a1, …
        let mut audio = Vec::new();
        let names = track_names(&src.audio, "Озвучка");
        let main = default_audio(&src.audio);
        for (i, track) in src.audio.iter().enumerate() {
            let dir = format!("a{i}");
            let out = temp.join(&dir);
            std::fs::create_dir_all(&out).map_err(io)?;
            self.ffmpeg(audio_args(source, &out, track.index), ENCODE_TIMEOUT)
                .await?;
            audio.push(AudioRendition {
                dir,
                name: names[i].clone(),
                language: track.language.clone(),
                default: i == main,
                rate: rate_of(&out)?,
            });
        }
        // Субтитры: s0, s1, … Не получилось перевести дорожку — серия всё равно нарезается без неё
        let mut subtitles = Vec::new();
        let names = track_names(&src.subtitles, "Субтитры");
        let russian_audio = src.audio.get(main).is_some_and(|t| t.language == "ru");
        for (i, track) in src.subtitles.iter().enumerate() {
            let dir = format!("s{i}");
            let out = temp.join(&dir);
            std::fs::create_dir_all(&out).map_err(io)?;
            if let Err(e) = self
                .ffmpeg(subtitle_args(source, &out, track.index), ENCODE_TIMEOUT)
                .await
            {
                eprintln!("субтитры {i} пропущены: {e}");
                continue;
            }
            let vtt = out.join("sub.vtt");
            let text = std::fs::read_to_string(&vtt).map_err(io)?;
            std::fs::write(&vtt, clean_vtt(&text)).map_err(io)?;
            std::fs::write(out.join("index.m3u8"), subtitle_playlist(src.duration)).map_err(io)?;
            subtitles.push(SubtitleRendition {
                dir,
                name: names[i].clone(),
                language: track.language.clone(),
                default: russian_audio && is_signs(&track.title),
            });
        }

        let av1 = master_playlist(&variants, &audio, &subtitles);
        std::fs::write(temp.join("av1.m3u8"), &av1).map_err(io)?;
        std::fs::write(temp.join("master.m3u8"), &av1).map_err(io)?;
        // Клиент берёт hevc.m3u8, если браузер умеет HEVC: копия 1080p и AV1 480p рядом — в плеере можно
        // выбрать качество, на медленной сети он сам уйдёт на 480p (hls.js переключает кодек на лету).
        // Без копии плейлист совпадает с av1.m3u8
        let hevc = hevc.map_or(av1, |v| {
            let mut all = variants.clone();
            all.push(v);
            master_playlist(&all, &audio, &subtitles)
        });
        std::fs::write(temp.join("hevc.m3u8"), hevc).map_err(io)?;
        std::fs::rename(&temp, &target).map_err(io)?;
        drop(guard);
        Ok(Packaged {
            key: storage::key(root, &target),
        })
    }

    /// Ступени AV1. На видеоядре место ждём, а не уходим на процессор: SVT-AV1 в десятки раз медленнее.
    /// Каждая следующая попытка начинает каталоги ступеней с чистого листа.
    async fn encode_av1(&self, source: &Path, outs: &[(PathBuf, u32)], src: &SourceInfo) -> Result<(), VideoError> {
        let fresh = || -> Result<(), VideoError> {
            for (out, _) in outs {
                let _ = std::fs::remove_dir_all(out);
                std::fs::create_dir_all(out).map_err(io)?;
            }
            Ok(())
        };
        if let Some(slot) = &self.gpu {
            let _permit = slot.clone().acquire_owned().await.map_err(|e| failed(e.to_string()))?;
            fresh()?;
            let args = av1_ladder_args_amf(source, outs, (src.width, src.height), src.fps);
            match self.ffmpeg(args, ENCODE_TIMEOUT).await {
                Ok(()) => return Ok(()),
                Err(e) => eprintln!("видеоядро не справилось, кодируем на процессоре: {e}"),
            }
        }
        fresh()?;
        for (out, h) in outs {
            self.ffmpeg(av1_cpu_args(self, source, out, *h, src.fps), ENCODE_TIMEOUT)
                .await?;
        }
        Ok(())
    }

    async fn variant(&self, dir: &Path, name: String) -> Result<Variant, VideoError> {
        let media_path = dir.join(MEDIA_FILE);
        // Только заголовок (EXT-X-MAP): в сжатых данных дальше байты «avcC» могут встретиться случайно
        let playlist = std::fs::read_to_string(dir.join("index.m3u8")).map_err(io)?;
        let head = init_len(&playlist).unwrap_or(INIT_HEAD).min(INIT_HEAD);
        let init = read_head(&media_path, head).map_err(io)?;
        let codecs =
            codec_string(&init).ok_or_else(|| failed("не удалось определить кодек HLS"))?;
        let json = self.probe_json(&media_path).await?;
        let size: SizeProbe = serde_json::from_str(&json).map_err(|e| failed(e.to_string()))?;
        let (width, height) = size
            .streams
            .iter()
            .find_map(|s| Some((s.width?, s.height?)))
            .ok_or_else(|| failed("не удалось определить размер кадра HLS"))?;
        Ok(Variant {
            name,
            width,
            height,
            codecs,
            rate: rate_of(dir)?,
        })
    }
}

/// Сколько байт начала файла ступени читать ради кодека, если плейлист не назвал длину заголовка.
const INIT_HEAD: u64 = 256 * 1024;

/// Длина заголовка fMP4 из плейлиста: #EXT-X-MAP:URI="…",BYTERANGE="<длина>@0".
fn init_len(playlist: &str) -> Option<u64> {
    let map = playlist.lines().find_map(|l| l.trim().strip_prefix("#EXT-X-MAP:"))?;
    let range = map.split("BYTERANGE=\"").nth(1)?;
    range.split(['@', '"']).next()?.parse().ok()
}

/// Начало файла: заголовок fMP4 со строкой кодека, без чтения всей ступени (сотни мегабайт).
fn read_head(path: &Path, limit: u64) -> std::io::Result<Vec<u8>> {
    use std::io::Read as _;
    let mut head = Vec::new();
    std::fs::File::open(path)?.take(limit).read_to_end(&mut head)?;
    Ok(head)
}

fn rate_of(dir: &Path) -> Result<Rate, VideoError> {
    let playlist = std::fs::read_to_string(dir.join("index.m3u8")).map_err(io)?;
    playlist_rate(&playlist, |name| {
        std::fs::metadata(dir.join(name)).ok().map(|m| m.len())
    })
    .ok_or_else(|| failed("пустой плейлист HLS"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ladder_skips_upscaling() {
        assert_eq!(ladder(1080, true), [480], "рядом с копией HEVC — только 480p");
        assert_eq!(ladder(360, true), [360]);
        assert_eq!(ladder(1080, false), [1080, 720, 480]);
        assert_eq!(ladder(720, false), [720, 480]);
        assert_eq!(ladder(361, false), [360]);
        // Видеоядро AMD: стороны кратны 64 и 16, иначе справа и снизу мусор
        assert_eq!(amf_size(854, 480), (832, 468 / 16 * 16));
        assert_eq!(amf_size(1920, 1080), (1920, 1072));
        assert_eq!(amf_size(1280, 720), (1280, 720));
        assert_eq!(amf_size(1080, 1920), (1024, 1808));
    }

    #[test]
    fn single_file_playlist() {
        // Одна ступень одним файлом: размеры сегментов берутся из диапазонов, файл не опрашивается
        let pl = "#EXTM3U
#EXT-X-MAP:URI=\"media.m4s\",BYTERANGE=\"1375@0\"
#EXTINF:4.0,
#EXT-X-BYTERANGE:1000@1375
media.m4s
#EXTINF:4.0,
#EXT-X-BYTERANGE:4000@2375
media.m4s
#EXTINF:0.5,
#EXT-X-BYTERANGE:1000@6375
media.m4s
#EXT-X-ENDLIST
";
        let rate = playlist_rate(pl, |_| None).unwrap();
        assert_eq!(rate.peak, 8000);
        assert_eq!(rate.average, 6000 * 8 * 10 / 85);
        assert_eq!(init_len(pl), Some(1375));
        assert_eq!(init_len("#EXTM3U
#EXT-X-MAP:URI=\"init.mp4\"
"), None);
    }

    #[test]
    fn reads_codec_strings() {
        let avc = [b"....avcC".as_slice(), &[1, 0x64, 0x00, 0x1f, 0xff]].concat();
        assert_eq!(codec_string(&avc).as_deref(), Some("avc1.64001f"));
        // seq_profile 0, level 8 (4.0), tier M, 10 бит
        let av1 = [b"....av1C".as_slice(), &[0x81, 0x08, 0x40, 0]].concat();
        assert_eq!(codec_string(&av1).as_deref(), Some("av01.0.08M.10"));
        // Main 10, ярус Main, уровень 4 (120), совместимость с Main 10, ограничения 0xB0
        let hevc = [b"....hvcC".as_slice(), &[1, 0x02, 0x20, 0, 0, 0, 0xb0, 0, 0, 0, 0, 0, 120]].concat();
        assert_eq!(codec_string(&hevc).as_deref(), Some("hvc1.2.4.L120.B0"));
    }

    #[test]
    fn measures_playlist_rate() {
        let pl = "#EXTM3U\n#EXTINF:4.0,\nseg_0.m4s\n#EXTINF:4.0,\nseg_1.m4s\n#EXTINF:0.5,\nseg_2.m4s\n#EXT-X-ENDLIST\n";
        let rate = playlist_rate(pl, |n| Some(if n == "seg_1.m4s" { 4000 } else { 1000 })).unwrap();
        assert_eq!(rate.peak, 8000);
        assert_eq!(rate.average, (6000.0 * 8.0 / 8.5) as u64);
    }

    #[test]
    fn writes_master_playlist() {
        let v = |name: &str, h, peak| Variant {
            name: name.into(),
            width: h * 16 / 9,
            height: h,
            codecs: "avc1.640028".into(),
            rate: Rate {
                peak,
                average: peak / 2,
            },
        };
        let rate = |peak| Rate {
            peak,
            average: peak - 2_000,
        };
        let audio = [
            AudioRendition {
                dir: "a0".into(),
                name: "Русский".into(),
                language: "ru".into(),
                default: true,
                rate: rate(130_000),
            },
            AudioRendition {
                dir: "a1".into(),
                name: "Японский".into(),
                language: "ja".into(),
                default: false,
                rate: rate(120_000),
            },
        ];
        let subs = [SubtitleRendition {
            dir: "s0".into(),
            name: "Надписи".into(),
            language: "ru".into(),
            default: true,
        }];
        let text = master_playlist(
            &[v("h1080", 1080, 5_000_000), v("h480", 480, 1_000_000)],
            &audio,
            &subs,
        );
        assert!(text.contains("TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"Русский\",LANGUAGE=\"ru\",DEFAULT=YES,AUTOSELECT=YES,URI=\"a0/index.m3u8\""));
        assert!(text.contains("NAME=\"Японский\",LANGUAGE=\"ja\",DEFAULT=NO"));
        assert!(text.contains("TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"Надписи\",LANGUAGE=\"ru\",DEFAULT=YES,AUTOSELECT=YES,URI=\"s0/index.m3u8\""));
        let first = text.find("h480/index.m3u8").unwrap();
        let second = text.find("h1080/index.m3u8").unwrap();
        assert!(first < second, "варианты по возрастанию битрейта");
        assert!(text.contains("BANDWIDTH=1130000,AVERAGE-BANDWIDTH=628000,RESOLUTION=853x480,CODECS=\"avc1.640028,mp4a.40.2\",AUDIO=\"aud\",SUBTITLES=\"subs\""));
        // Без звука и субтитров — только видео
        let bare = master_playlist(&[v("h480", 480, 1_000_000)], &[], &[]);
        assert!(bare.contains("CODECS=\"avc1.640028\"\n"));
    }

    #[test]
    fn parses_source() {
        let json = r#"{"streams":[{"codec_type":"video","codec_name":"h264","width":1920,"height":1080,"avg_frame_rate":"24000/1001"},
            {"codec_type":"audio","codec_name":"aac","tags":{"language":"jpn","title":"Original"}},
            {"codec_type":"audio","codec_name":"aac","tags":{"language":"rus","title":"AniLibria"}},
            {"codec_type":"subtitle","codec_name":"hdmv_pgs_subtitle","tags":{"language":"rus"}},
            {"codec_type":"subtitle","codec_name":"ass","tags":{"language":"rus","title":"Надписи"}}],
            "format":{"duration":"1420.5"}}"#;
        let s = parse_source(json).unwrap();
        assert_eq!(s.short, 1080);
        assert!(!s.hevc, "H.264 не копируется");
        let hevc = r#"{"streams":[{"codec_type":"video","codec_name":"hevc","profile":"Main 10","pix_fmt":"yuv420p10le","width":1920,"height":1080}]}"#;
        assert!(parse_source(hevc).unwrap().hevc);
        let rext = r#"{"streams":[{"codec_type":"video","codec_name":"hevc","profile":"Rext","pix_fmt":"yuv444p","width":1920,"height":1080}]}"#;
        assert!(!parse_source(rext).unwrap().hevc, "4:4:4 браузеры не играют");
        assert!((s.fps - 23.976).abs() < 0.01);
        assert_eq!(s.audio.len(), 2);
        assert_eq!(default_audio(&s.audio), 1, "русская озвучка по умолчанию");
        assert_eq!(s.audio[1].index, 1);
        // Картиночные субтитры пропущены, номер среди субтитров сохраняется
        assert_eq!(s.subtitles, vec![Track { index: 1, language: "ru".into(), title: "Надписи".into() }]);
        assert!(is_signs(&s.subtitles[0].title));
        assert_eq!(s.duration, 1420.5);
        assert_eq!(
            track_names(&s.audio, "Озвучка"),
            ["Японский — Original", "Русский — AniLibria"]
        );
    }

    #[test]
    fn names_tracks_without_tags() {
        let t = |language: &str| Track { index: 0, language: language.into(), title: String::new() };
        assert_eq!(track_names(&[t(""), t("ru"), t("ru")], "Озвучка"), ["Озвучка 1", "Русский", "Русский 2"]);
    }

    #[test]
    fn sizes_rungs_like_cpu_scale() {
        assert_eq!(rung_size(1920, 1080, 720), (1280, 720));
        assert_eq!(rung_size(1920, 1080, 480), (854, 480));
        assert_eq!(rung_size(1080, 1920, 720), (720, 1280));
    }

    #[test]
    fn encodes_av1_ladder_on_gpu() {
        let outs = vec![(PathBuf::from("o/a720"), 720), (PathBuf::from("o/a480"), 480)];
        let args = av1_ladder_args_amf(Path::new("src.mkv"), &outs, (1920, 1080), 23.976).join(" ");
        // Декодирует процессор: целиком на видеоядре кадры из 10-битного HEVC портятся
        assert!(args.starts_with("-v error -y -i src.mkv"));
        assert!(!args.contains("hwaccel") && !args.contains("vpp_amf"));
        assert!(args.contains("[s0]scale=1280:720:flags=bicubic,format=nv12[v0]"));
        assert!(args.contains("-map [v0] -c:v av1_amf -quality quality -rc vbr_peak -b:v 1100k -maxrate 1800k -bufsize 3600k -g 96"));
    }

    #[test]
    fn drops_ass_drawings_from_vtt() {
        let vtt = "WEBVTT

00:01.000 --> 00:02.000
m 0 0 m 1221 87 l 1753.5 87 l 1755 154.5

00:03.000 --> 00:04.000
<b>Хорошо!</b>
m 0 0 l 10 10

00:05.000 --> 00:06.000
В 3 м от нас
";
        assert_eq!(
            clean_vtt(vtt),
            "WEBVTT

00:03.000 --> 00:04.000
<b>Хорошо!</b>

00:05.000 --> 00:06.000
В 3 м от нас
"
        );
    }

    #[test]
    fn writes_subtitle_playlist() {
        let p = subtitle_playlist(1420.4);
        assert!(p.contains("#EXT-X-TARGETDURATION:1421\n"));
        assert!(p.contains("#EXTINF:1420.400,\nsub.vtt\n#EXT-X-ENDLIST"));
    }
}
