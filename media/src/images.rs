//! Картинки: проверка, уменьшение и перекодирование в webp и AVIF.
//!
//! medium — не шире 1920 px; small — квадрат 320 px для сеток и превью. У аватара small нет:
//! его показывают кругом из medium. Имя файла — хеш содержимого medium (webp), поэтому одинаковые
//! картинки не занимают место дважды, а адрес можно кэшировать навсегда.
//!
//! Рядом с каждой картинкой лежат варианты для разных экранов, клиент выбирает их через srcset:
//!   <путь>.webp, <путь>.avif             — полный размер (до 1920 px)
//!   <путь>-960.webp, <путь>-960.avif     — планшеты и ноутбуки
//!   <путь>-480.webp, <путь>-480.avif     — телефоны
//! Картинка уже варианта не увеличивается: тогда вариант — та же картинка. У small — только .webp и .avif.
//! AVIF при том же качестве примерно на треть легче webp; webp остаётся для браузеров без AVIF.

use std::hash::Hasher;
use std::path::Path;

use fast_image_resize as fr;
use image::codecs::avif::AvifEncoder;
use image::{DynamicImage, ImageEncoder, ImageFormat};
use twox_hash::XxHash64;

use crate::storage;

const MEDIUM_WIDTH: u32 = 1920;
const SMALL_SIDE: u32 = 320;
/// Ширины вариантов меньше medium: телефон и планшет. Суффикс имени — ширина.
pub const VARIANT_WIDTHS: [u32; 2] = [480, 960];

const WEBP_QUALITY: f32 = 85.0;
const SMALL_WEBP_QUALITY: f32 = 60.0;
/// Качество AVIF (1–100): 70 — без заметной «мыльности» на артах, файл всё ещё меньше webp 85.
const AVIF_QUALITY: u8 = 70;
const SMALL_AVIF_QUALITY: u8 = 50;
/// Скорость кодера AVIF (1 — медленно и лучше, 10 — быстро). 7 — разумная цена за загрузку.
const AVIF_SPEED: u8 = 7;

/// Ошибка, которую можно показать человеку как есть, или внутренняя.
#[derive(Debug)]
pub enum ImageError {
    Rejected(String),
    Internal(String),
}

fn internal(e: impl std::fmt::Display) -> ImageError {
    ImageError::Internal(e.to_string())
}

pub struct Saved {
    pub medium: String,
    pub small: String,
    pub vertical: bool,
    pub kind: String,
    /// Размер исходной картинки, px.
    pub width: u32,
    pub height: u32,
}

/// Файл варианта: суффикс к пути ("" или "-960") и расширение.
struct File {
    suffix: String,
    ext: &'static str,
    data: Vec<u8>,
}

/// Готовые варианты одной картинки. Первый файл — medium в webp: по нему считается имя.
struct Set {
    files: Vec<File>,
}

struct Encoded {
    medium: Set,
    small: Option<Set>,
    vertical: bool,
}

fn rejected(message: &str) -> ImageError {
    ImageError::Rejected(message.to_string())
}

/// Проверяет и кодирует картинку. Тяжёлая работа: вызывать из пула блокирующих задач.
pub fn save(root: &Path, dir: &str, data: &[u8], avatar: bool) -> Result<Saved, ImageError> {
    // Формат — по первым байтам файла, а не по имени или заявленному типу
    let format =
        image::guess_format(data).map_err(|_| rejected("Можно загружать только картинки"))?;
    // GIF пока не поддерживаем: анимация не сохраняется, а перекодирование теряет кадры
    if format == ImageFormat::Gif {
        return Err(rejected("GIF пока не поддерживается"));
    }
    let kind = format
        .extensions_str()
        .first()
        .copied()
        .unwrap_or("webp")
        .to_string();
    let img = image::load_from_memory(data)
        .map_err(|_| rejected("Не удалось прочитать картинку: файл повреждён"))?;
    let (width, height) = (img.width(), img.height());
    let encoded = encode(&img, avatar)?;

    let medium = write_set(root, dir, &encoded.medium)?;
    let small = match &encoded.small {
        Some(set) => write_set(root, dir, set)?,
        None => String::new(),
    };
    Ok(Saved {
        medium,
        small,
        vertical: encoded.vertical,
        kind,
        width,
        height,
    })
}

fn encode(img: &DynamicImage, avatar: bool) -> Result<Encoded, ImageError> {
    let img = rgb(img);
    let vertical = img.height() > img.width();
    let medium = fit_width(&img, MEDIUM_WIDTH)?;
    // Варианты и small кодируются параллельно: AVIF заметно медленнее webp
    std::thread::scope(|scope| {
        let small = (!avatar).then(|| {
            scope.spawn(|| {
                let square = resize(&img, SMALL_SIDE, SMALL_SIDE, true)?;
                Ok::<_, ImageError>(Set {
                    files: vec![
                        file("", "webp", webp(&square, SMALL_WEBP_QUALITY)?),
                        file("", "avif", avif(&square, SMALL_AVIF_QUALITY)?),
                    ],
                })
            })
        });
        let medium = variants(scope, &medium)?;
        let small = match small {
            Some(handle) => Some(
                handle
                    .join()
                    .map_err(|_| internal("сбой при кодировании small"))??,
            ),
            None => None,
        };
        Ok(Encoded {
            medium,
            small,
            vertical,
        })
    })
}

/// medium и варианты по ширине, каждый в webp и AVIF.
fn variants<'s>(
    scope: &'s std::thread::Scope<'s, '_>,
    medium: &'s DynamicImage,
) -> Result<Set, ImageError> {
    // Вариант не уже medium — та же картинка: её не кодируем второй раз, а берём готовые байты medium
    let (smaller, same): (Vec<u32>, Vec<u32>) =
        VARIANT_WIDTHS.iter().partition(|&&w| medium.width() > w);
    let encode = |suffix: String, img: &DynamicImage| {
        Ok::<_, ImageError>([
            file(&suffix, "webp", webp(img, WEBP_QUALITY)?),
            file(&suffix, "avif", avif(img, AVIF_QUALITY)?),
        ])
    };
    // Каждый вариант уменьшается в своём потоке, вместе с кодированием
    let jobs: Vec<_> = smaller
        .into_iter()
        .map(|w| scope.spawn(move || encode(format!("-{w}"), &fit_width(medium, w)?)))
        .collect();
    // medium — в этом потоке: он самый долгий, отдельный поток ему не нужен
    let medium_files = encode(String::new(), medium)?;
    let mut files = Vec::with_capacity((VARIANT_WIDTHS.len() + 1) * 2);
    for w in same {
        files.extend(medium_files.iter().map(|f| File {
            suffix: format!("-{w}"),
            ext: f.ext,
            data: f.data.clone(),
        }));
    }
    // Первым — medium webp: по нему считается имя набора
    files.splice(0..0, medium_files);
    for job in jobs {
        let pair = job.join().map_err(|_| internal("сбой при кодировании"))??;
        files.extend(pair);
    }
    Ok(Set { files })
}

fn file(suffix: &str, ext: &'static str, data: Vec<u8>) -> File {
    File {
        suffix: suffix.to_string(),
        ext,
        data,
    }
}

/// Не шире `width`; меньшую картинку не увеличиваем.
fn fit_width(img: &DynamicImage, width: u32) -> Result<DynamicImage, ImageError> {
    let (w, h) = (img.width(), img.height());
    if w <= width {
        return Ok(img.clone());
    }
    let height = (f64::from(h) * f64::from(width) / f64::from(w))
        .round()
        .max(1.0) as u32;
    resize(img, width, height, false)
}

/// Уменьшение на SIMD (fast_image_resize), фильтр CatmullRom — тот же, что был в imageops.
/// `fill` — заполнить размер целиком, обрезав лишнее по краям поровну (квадрат small).
/// Прозрачность учитывается: цвет полупрозрачных краёв не темнеет.
fn resize(img: &DynamicImage, width: u32, height: u32, fill: bool) -> Result<DynamicImage, ImageError> {
    let mut dst = DynamicImage::new(width, height, img.color());
    let mut options = fr::ResizeOptions::new()
        .resize_alg(fr::ResizeAlg::Convolution(fr::FilterType::CatmullRom));
    if fill {
        options = options.fit_into_destination(None);
    }
    fr::Resizer::new()
        .resize(img, &mut dst, &options)
        .map_err(|e| internal(format!("уменьшение: {e}")))?;
    Ok(dst)
}

/// libwebp и AVIF принимают 8-битные RGB(A): 16-битный PNG и прочее приводим заранее.
fn rgb(img: &DynamicImage) -> DynamicImage {
    match img {
        DynamicImage::ImageRgb8(_) | DynamicImage::ImageRgba8(_) => img.clone(),
        other if other.color().has_alpha() => DynamicImage::ImageRgba8(other.to_rgba8()),
        other => DynamicImage::ImageRgb8(other.to_rgb8()),
    }
}

fn webp(img: &DynamicImage, quality: f32) -> Result<Vec<u8>, ImageError> {
    let encoder = webp::Encoder::from_image(img).map_err(|e| internal(format!("webp: {e}")))?;
    Ok(encoder.encode(quality).to_vec())
}

fn avif(img: &DynamicImage, quality: u8) -> Result<Vec<u8>, ImageError> {
    let mut out = Vec::new();
    let encoder = AvifEncoder::new_with_speed_quality(&mut out, AVIF_SPEED, quality);
    encoder
        .write_image(
            img.as_bytes(),
            img.width(),
            img.height(),
            img.color().into(),
        )
        .map_err(|e| internal(format!("avif: {e}")))?;
    Ok(out)
}

fn hash_hex(data: &[u8]) -> String {
    let mut hasher = XxHash64::with_seed(0xabcd_1234);
    hasher.write(data);
    format!("{:016x}", hasher.finish())
}

/// Пишет набор как `<dir><2 знака хеша>/<хеш><суффикс>.<расширение>` и возвращает путь без расширения.
fn write_set(root: &Path, dir: &str, set: &Set) -> Result<String, ImageError> {
    let hash = hash_hex(&set.files[0].data);
    let rel = format!("{dir}{}/{hash}", &hash[..2]);
    for f in &set.files {
        let full = storage::resolve(root, &format!("{rel}{}.{}", f.suffix, f.ext))
            .ok_or_else(|| rejected("Недопустимый каталог"))?;
        write_file(&full, &f.data)?;
    }
    Ok(rel)
}

/// Атомарная запись. Тот же хеш — тот же файл: существующий не перезаписываем.
fn write_file(full: &Path, data: &[u8]) -> Result<(), ImageError> {
    if full.exists() {
        return Ok(());
    }
    if let Some(parent) = full.parent() {
        std::fs::create_dir_all(parent).map_err(internal)?;
    }
    let temp = full.with_extension(format!("{}.tmp", uuid::Uuid::new_v4()));
    std::fs::write(&temp, data).map_err(internal)?;
    if let Err(e) = std::fs::rename(&temp, full) {
        let _ = std::fs::remove_file(&temp);
        if !full.exists() {
            return Err(internal(e));
        }
    }
    Ok(())
}

/// Дополняет картинку, сохранённую до появления вариантов (`<путь>.webp`), файлами AVIF и вариантами по ширине.
/// Возвращает false, если делать нечего. Исходник — сам webp: качество чуть ниже, чем из оригинала, но оригинала уже нет.
pub fn backfill(webp_path: &Path) -> Result<bool, ImageError> {
    let stem = webp_path.with_extension("");
    let name = stem
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_default();
    // Сами варианты (…-480.webp) не дополняем
    if is_variant_name(&name) {
        return Ok(false);
    }
    let with = |suffix: &str, ext: &str| {
        let mut s = stem.clone().into_os_string();
        s.push(format!("{suffix}.{ext}"));
        std::path::PathBuf::from(s)
    };
    let mut wanted = vec![(String::new(), "avif")];
    for w in VARIANT_WIDTHS {
        wanted.push((format!("-{w}"), "webp"));
        wanted.push((format!("-{w}"), "avif"));
    }
    if wanted.iter().all(|(s, e)| with(s, e).exists()) {
        return Ok(false);
    }
    let img =
        image::open(webp_path).map_err(|e| internal(format!("{}: {e}", webp_path.display())))?;
    let img = rgb(&img);
    std::thread::scope(|scope| {
        let set = variants(scope, &img)?;
        for f in set.files {
            // webp полного размера уже есть — его не трогаем
            if f.suffix.is_empty() && f.ext == "webp" {
                continue;
            }
            write_file(&with(&f.suffix, f.ext), &f.data)?;
        }
        Ok(true)
    })
}

/// Имя варианта по ширине: "<хеш>-480".
fn is_variant_name(name: &str) -> bool {
    name.rsplit_once('-')
        .is_some_and(|(_, w)| VARIANT_WIDTHS.iter().any(|v| v.to_string() == w))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn png(w: u32, h: u32) -> Vec<u8> {
        let img =
            DynamicImage::ImageRgb8(image::RgbImage::from_pixel(w, h, image::Rgb([200, 80, 40])));
        let mut out = std::io::Cursor::new(Vec::new());
        img.write_to(&mut out, ImageFormat::Png).unwrap();
        out.into_inner()
    }

    fn temp_root() -> std::path::PathBuf {
        std::env::temp_dir().join(format!("media-test-{}", uuid::Uuid::new_v4()))
    }

    #[test]
    fn saves_medium_small_and_variants() {
        let root = temp_root();
        let saved = save(&root, "posts/", &png(2400, 1200), false).unwrap();
        assert!(saved.medium.starts_with("posts/"));
        assert!(!saved.small.is_empty());
        assert!(!saved.vertical);
        assert_eq!(saved.kind, "png");
        let open = |rel: String| image::open(root.join(rel)).unwrap();
        assert_eq!(open(format!("{}.webp", saved.medium)).width(), 1920);
        assert_eq!(open(format!("{}-960.webp", saved.medium)).width(), 960);
        assert_eq!(open(format!("{}-480.webp", saved.medium)).width(), 480);
        for suffix in ["", "-960", "-480"] {
            let avif = root.join(format!("{}{suffix}.avif", saved.medium));
            assert!(std::fs::read(&avif)
                .unwrap()
                .windows(4)
                .any(|w| w == b"avif"));
        }
        let small = open(format!("{}.webp", saved.small));
        assert_eq!((small.width(), small.height()), (320, 320));
        assert!(root.join(format!("{}.avif", saved.small)).exists());
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn transparent_picture_keeps_alpha_and_color() {
        let root = temp_root();
        // Полупрозрачный красный: при неверном учёте альфы цвет после уменьшения темнеет
        let img = DynamicImage::ImageRgba8(image::RgbaImage::from_pixel(
            2000,
            1000,
            image::Rgba([255, 0, 0, 128]),
        ));
        let mut buf = std::io::Cursor::new(Vec::new());
        img.write_to(&mut buf, ImageFormat::Png).unwrap();
        let saved = save(&root, "posts/", &buf.into_inner(), false).unwrap();
        let open = |rel: String| image::open(root.join(rel)).unwrap().to_rgba8();
        let medium = open(format!("{}-960.webp", saved.medium));
        assert_eq!((medium.width(), medium.height()), (960, 480));
        let p = medium.get_pixel(480, 240);
        assert!(p[0] > 240 && p[1] < 15 && p[3] > 100 && p[3] < 160, "пиксель {p:?}");
        let small = open(format!("{}.webp", saved.small));
        assert_eq!((small.width(), small.height()), (320, 320));
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn narrow_picture_reuses_medium_for_wider_variant() {
        let root = temp_root();
        let saved = save(&root, "posts/", &png(886, 1920), false).unwrap();
        let read = |name: String| std::fs::read(root.join(name)).unwrap();
        for ext in ["webp", "avif"] {
            assert_eq!(
                read(format!("{}.{ext}", saved.medium)),
                read(format!("{}-960.{ext}", saved.medium)),
                "-960.{ext} — копия medium"
            );
        }
        let w480 = image::open(root.join(format!("{}-480.webp", saved.medium))).unwrap();
        assert_eq!((w480.width(), w480.height()), (480, 1040));
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn small_picture_is_not_upscaled() {
        let root = temp_root();
        let saved = save(&root, "avatars/", &png(300, 400), true).unwrap();
        assert!(saved.small.is_empty());
        assert!(saved.vertical);
        let medium = std::fs::read(root.join(format!("{}.webp", saved.medium))).unwrap();
        let variant = std::fs::read(root.join(format!("{}-960.webp", saved.medium))).unwrap();
        assert_eq!(medium, variant);
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn backfills_old_pictures() {
        let root = temp_root();
        std::fs::create_dir_all(&root).unwrap();
        let old = root.join("0123456789abcdef.webp");
        let img = image::load_from_memory(&png(1200, 600)).unwrap();
        std::fs::write(&old, webp(&rgb(&img), 80.0).unwrap()).unwrap();
        assert!(backfill(&old).unwrap());
        assert!(root.join("0123456789abcdef.avif").exists());
        assert_eq!(
            image::open(root.join("0123456789abcdef-960.webp"))
                .unwrap()
                .width(),
            960
        );
        assert!(!backfill(&old).unwrap(), "второй раз делать нечего");
        assert!(!backfill(&root.join("0123456789abcdef-480.webp")).unwrap());
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn rejects_non_images_and_escapes() {
        let root = std::env::temp_dir();
        assert!(matches!(
            save(&root, "posts/", b"not an image", false),
            Err(ImageError::Rejected(_))
        ));
        assert!(matches!(
            save(&root, "../x/", &png(10, 10), false),
            Err(ImageError::Rejected(_))
        ));
    }
}
