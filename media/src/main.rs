//! Сервис media для AniDale: картинки в webp и сжатие видео в AV1 по gRPC (proto/media/v1/media.proto).
//!
//! Состояния нет: Go-сервер решает, что и когда обрабатывать, media делает тяжёлую работу
//! и пишет результат в общее хранилище.
//!
//! Окружение:
//!   STORAGE_DIR      корень хранилища (тот же, что у Go-сервера), обязательно
//!   MEDIA_ADDR       адрес gRPC, по умолчанию 127.0.0.1:50051 — только локальная машина
//!   FFMPEG_PATH, FFPROBE_PATH   пути к ffmpeg и ffprobe, если их нет в PATH
//!   AV1_PRESET (0–13, 8), AV1_CRF (1–63, 34)   скорость и качество SVT-AV1
//!   MEDIA_TRANSCODE=off   не сжимать видео
//!   HLS_GPU=amf           AV1 серий кодирует видеоядро AMD (HLS_GPU_SLOTS серий за раз); без него — SVT-AV1 на процессоре
//!   STORAGE_PUBLIC_URL    публичный адрес бакета S3: серии, которых нет на диске, читаются оттуда
//!   HLS_COPY=off          кодировать в AV1 и HEVC-исходники (по умолчанию HEVC копируется как есть)
//!
//! `anidale-media backfill` — один раз дополнить старые картинки файлами AVIF и вариантами по ширине.
//! `anidale-media repeats <серия> <другая>` — найти опенинг и эндинг серии по совпадению с другой.

mod hls;
mod images;
mod repeats;
mod storage;
mod video;

use std::path::PathBuf;
use std::sync::Arc;

use tokio::sync::Semaphore;
use tonic::{Request, Response, Status};

pub mod pb {
    tonic::include_proto!("media.v1");
}

use pb::media_server::{Media, MediaServer};

struct Service {
    root: PathBuf,
    tools: video::Tools,
    transcode_enabled: bool,
    /// Картинка занимает ядро и держит кадр в памяти: не больше одной на ядро, остальные ждут.
    images: Arc<Semaphore>,
}

fn env_int(key: &str, fallback: u32, min: u32, max: u32) -> u32 {
    std::env::var(key)
        .ok()
        .and_then(|v| v.trim().parse().ok())
        .filter(|v| (min..=max).contains(v))
        .unwrap_or(fallback)
}

fn log(level: &str, message: impl AsRef<str>) {
    eprintln!("{} {level} {}", now(), message.as_ref());
}

fn now() -> String {
    let secs = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let (h, m, s) = ((secs / 3600) % 24, (secs / 60) % 60, secs % 60);
    format!("{h:02}:{m:02}:{s:02}Z")
}

#[tonic::async_trait]
impl Media for Service {
    async fn save_image(
        &self,
        request: Request<pb::SaveImageRequest>,
    ) -> Result<Response<pb::SaveImageResponse>, Status> {
        let req = request.into_inner();
        if !req.dir.ends_with('/') {
            return Err(Status::invalid_argument(
                "каталог должен заканчиваться на /",
            ));
        }
        let _permit = self
            .images
            .acquire()
            .await
            .map_err(|_| Status::unavailable("сервис останавливается"))?;
        let root = self.root.clone();
        let started = std::time::Instant::now();
        let saved = tokio::task::spawn_blocking(move || {
            // Большая картинка лежит в хранилище: Go-сервер принял её потоком и передал путь
            if req.source.is_empty() {
                images::save(&root, &req.dir, &req.data, req.avatar)
            } else {
                let full = storage::resolve(&root, &req.source)
                    .ok_or_else(|| images::ImageError::Rejected("Неверный путь картинки".into()))?;
                let data = std::fs::read(&full).map_err(|e| {
                    images::ImageError::Internal(format!("не удалось прочитать {}: {e}", req.source))
                })?;
                images::save(&root, &req.dir, &data, req.avatar)
            }
        })
        .await
        .map_err(|e| Status::internal(format!("сбой обработки картинки: {e}")))?;
        match saved {
            Ok(s) => {
                log(
                    "INFO",
                    format!(
                        "картинка {}x{} {} обработана за {} мс → {}",
                        s.width,
                        s.height,
                        s.kind,
                        started.elapsed().as_millis(),
                        s.medium
                    ),
                );
                Ok(Response::new(pb::SaveImageResponse {
                medium: s.medium,
                small: s.small,
                vertical: s.vertical,
                r#type: s.kind,
                width: s.width as i32,
                height: s.height as i32,
                }))
            }
            // InvalidArgument — текст для человека, Go-сервер показывает его как есть
            Err(images::ImageError::Rejected(m)) => Err(Status::invalid_argument(m)),
            Err(images::ImageError::Internal(m)) => {
                log("ERROR", format!("картинка: {m}"));
                Err(Status::internal(m))
            }
        }
    }

    async fn transcode(
        &self,
        request: Request<pb::TranscodeRequest>,
    ) -> Result<Response<pb::TranscodeResponse>, Status> {
        if !self.transcode_enabled {
            return Err(Status::failed_precondition("сжатие видео недоступно"));
        }
        let request = request.into_inner();
        let source = request.source;
        let hls_dir = Some(request.hls_dir).filter(|d| !d.is_empty());
        let started = std::time::Instant::now();
        // Если Go-сервер оборвёт вызов, future будет брошен, а ffmpeg убит (kill_on_drop)
        match self
            .tools
            .transcode(&self.root, &source, hls_dir.as_deref(), request.user_video)
            .await
        {
            Ok(out) => {
                log(
                    "INFO",
                    format!(
                        "{source} сжато за {:.0} с{}",
                        started.elapsed().as_secs_f64(),
                        if out.hls.is_some() {
                            ", HLS готов"
                        } else if out.av1.is_some() {
                            ""
                        } else {
                            ": AV1 не дал выигрыша"
                        }
                    ),
                );
                Ok(Response::new(pb::TranscodeResponse {
                    compat: out.compat.unwrap_or_default(),
                    av1: out.av1.unwrap_or_default(),
                    compat_size: out.compat_size,
                    hls: out.hls.unwrap_or_default(),
                }))
            }
            Err(video::VideoError::Rejected(m)) => Err(Status::invalid_argument(m)),
            Err(video::VideoError::Failed(m)) => Err(Status::internal(m)),
        }
    }

    async fn prepare_video(
        &self,
        request: Request<pb::PrepareVideoRequest>,
    ) -> Result<Response<pb::PrepareVideoResponse>, Status> {
        let request = request.into_inner();
        match self
            .tools
            .prepare(&self.root, &request.source, request.faststart)
            .await
        {
            Ok(meta) => Ok(Response::new(pb::PrepareVideoResponse {
                duration: meta.duration,
                width: meta.width,
                height: meta.height,
                video_codec: meta.video_codec,
                audio_codec: meta.audio_codec,
                repacked: meta.repacked,
            })),
            Err(video::PrepareError::Unavailable) => {
                Err(Status::failed_precondition("ffprobe не найден"))
            }
            Err(video::PrepareError::Video(video::VideoError::Rejected(m))) => {
                Err(Status::invalid_argument(m))
            }
            Err(video::PrepareError::Video(video::VideoError::Failed(m))) => {
                Err(Status::internal(m))
            }
        }
    }

    async fn capabilities(
        &self,
        _: Request<pb::CapabilitiesRequest>,
    ) -> Result<Response<pb::CapabilitiesResponse>, Status> {
        let reason = if self.transcode_enabled {
            String::new()
        } else {
            "сжатие выключено или нет ffmpeg с кодерами".into()
        };
        Ok(Response::new(pb::CapabilitiesResponse {
            transcode: self.transcode_enabled,
            reason,
        }))
    }

    async fn find_repeats(
        &self,
        request: Request<pb::FindRepeatsRequest>,
    ) -> Result<Response<pb::FindRepeatsResponse>, Status> {
        let request = request.into_inner();
        let started = std::time::Instant::now();
        match self
            .tools
            .find_repeats(&self.root, &request.source, &request.other)
            .await
        {
            Ok(m) => {
                log(
                    "INFO",
                    format!(
                        "{}: опенинг {:.0}–{:.0} с, эндинг {:.0}–{:.0} с, за {:.1} с",
                        request.source,
                        m.opening_start,
                        m.opening_end,
                        m.ending_start,
                        m.ending_end,
                        started.elapsed().as_secs_f64()
                    ),
                );
                Ok(Response::new(pb::FindRepeatsResponse {
                    opening_start: m.opening_start,
                    opening_end: m.opening_end,
                    ending_start: m.ending_start,
                    ending_end: m.ending_end,
                }))
            }
            Err(video::VideoError::Rejected(m)) => Err(Status::invalid_argument(m)),
            Err(video::VideoError::Failed(m)) => Err(Status::internal(m)),
        }
    }
}

/// Проверяет ffmpeg и кодеры один раз при запуске.
async fn check_transcode(tools: &video::Tools) -> bool {
    if std::env::var("MEDIA_TRANSCODE")
        .map(|v| v.trim() == "off")
        .unwrap_or(false)
    {
        log("INFO", "сжатие видео выключено (MEDIA_TRANSCODE=off)");
        return false;
    }
    match tools.missing_encoders().await {
        None => {
            log(
                "WARN",
                "ffmpeg не найден: видео не сжимаются. Установите ffmpeg или задайте FFMPEG_PATH",
            );
            false
        }
        Some(missing) if !missing.is_empty() => {
            log(
                "WARN",
                format!(
                    "в ffmpeg нет кодеров {}: видео не сжимаются",
                    missing.join(", ")
                ),
            );
            false
        }
        Some(_) => true,
    }
}

/// `anidale-media backfill`: дополняет картинки, сохранённые до появления AVIF и вариантов по ширине.
/// Можно запускать повторно и при работающем сервисе: готовые файлы пропускаются.
fn backfill(root: &std::path::Path) -> Result<(), Box<dyn std::error::Error>> {
    let mut queue = Vec::new();
    let mut dirs = vec![root.to_path_buf()];
    while let Some(dir) = dirs.pop() {
        for entry in std::fs::read_dir(&dir)? {
            let path = entry?.path();
            if path.is_dir() {
                // Нарезанные серии и временные каталоги картинок не содержат
                let name = path
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_default();
                if name != "hls" && !name.starts_with('.') {
                    dirs.push(path);
                }
            } else if path.extension().is_some_and(|e| e == "webp") {
                queue.push(path);
            }
        }
    }
    let total = queue.len();
    log("INFO", format!("backfill: найдено {total} картинок webp"));
    let queue = std::sync::Mutex::new(queue);
    let done = std::sync::atomic::AtomicUsize::new(0);
    let failed = std::sync::atomic::AtomicUsize::new(0);
    // Кодер AVIF сам распараллеливается, поэтому картинок одновременно — половина ядер
    let workers = std::thread::available_parallelism()
        .map(|n| n.get() / 2)
        .unwrap_or(1)
        .max(1);
    std::thread::scope(|scope| {
        for _ in 0..workers {
            scope.spawn(|| loop {
                let Some(path) = queue.lock().unwrap().pop() else {
                    break;
                };
                match images::backfill(&path) {
                    Ok(true) => {
                        let n = done.fetch_add(1, std::sync::atomic::Ordering::Relaxed) + 1;
                        if n.is_multiple_of(50) {
                            log("INFO", format!("backfill: дополнено {n}"));
                        }
                    }
                    Ok(false) => {}
                    Err(e) => {
                        failed.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                        log("WARN", format!("backfill: {}: {e:?}", path.display()));
                    }
                }
            });
        }
    });
    log(
        "INFO",
        format!(
            "backfill готов: дополнено {}, ошибок {}, всего webp {total}",
            done.into_inner(),
            failed.into_inner()
        ),
    );
    Ok(())
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let root = PathBuf::from(
        std::env::var("STORAGE_DIR").map_err(|_| "задайте STORAGE_DIR — корень хранилища")?,
    );
    std::fs::create_dir_all(&root)?;
    if std::env::args().nth(1).as_deref() == Some("backfill") {
        return backfill(&root);
    }
    let addr = std::env::var("MEDIA_ADDR")
        .unwrap_or_else(|_| "127.0.0.1:50051".into())
        .parse()?;
    let tools = video::Tools {
        ffmpeg: std::env::var("FFMPEG_PATH").unwrap_or_else(|_| "ffmpeg".into()),
        ffprobe: std::env::var("FFPROBE_PATH").unwrap_or_else(|_| "ffprobe".into()),
        av1_preset: env_int("AV1_PRESET", 8, 0, 13),
        av1_crf: env_int("AV1_CRF", 34, 1, 63),
        hls_copy: std::env::var("HLS_COPY").map(|v| v.trim() != "off").unwrap_or(true),
        gpu: (std::env::var("HLS_GPU").map(|v| v.trim() == "amf").unwrap_or(false))
            .then(|| Arc::new(Semaphore::new(env_int("HLS_GPU_SLOTS", 1, 1, 4) as usize))),
    };
    // anidale-media repeats <серия> <другая серия>: проверить поиск опенинга и эндинга на файлах
    if std::env::args().nth(1).as_deref() == Some("repeats") {
        let arg = |n| std::env::args().nth(n).ok_or("нужны два ключа серий в хранилище");
        let m = tools.find_repeats(&root, &arg(2)?, &arg(3)?).await.map_err(|e| e.to_string())?;
        println!("опенинг {:.1}–{:.1} с, эндинг {:.1}–{:.1} с", m.opening_start, m.opening_end, m.ending_start, m.ending_end);
        return Ok(());
    }
    let transcode_enabled = check_transcode(&tools).await;
    let cores = std::thread::available_parallelism()
        .map(|n| n.get())
        .unwrap_or(2);
    let service = Service {
        root: root.clone(),
        tools,
        transcode_enabled,
        images: Arc::new(Semaphore::new(cores)),
    };

    log(
        "INFO",
        format!(
            "media слушает {addr}, хранилище {}, сжатие видео: {}",
            root.display(),
            if transcode_enabled {
                "включено"
            } else {
                "выключено"
            }
        ),
    );
    tonic::transport::Server::builder()
        .add_service(
            MediaServer::new(service)
                // Небольшие картинки приходят байтами, большие — путём в хранилище (source)
                .max_decoding_message_size(8 * 1024 * 1024),
        )
        .serve_with_shutdown(addr, async {
            let _ = tokio::signal::ctrl_c().await;
            log("INFO", "media останавливается");
        })
        .await?;
    Ok(())
}
