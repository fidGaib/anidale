//! Замер стадий обработки картинки так же, как в src/images.rs: декодирование, уменьшение,
//! webp и AVIF. Плюс сравнение обычного уменьшения из `image` с SIMD-уменьшением fast_image_resize.
//!
//! Запуск: cargo run --release --example bench_images -- <путь к картинке>
//! С ассемблером AVIF: добавьте `--features asm` (см. Cargo.toml).

use std::time::Instant;

use image::codecs::avif::AvifEncoder;
use image::imageops::FilterType;
use image::{DynamicImage, ImageEncoder};

fn ms(t: Instant) -> f64 {
    t.elapsed().as_secs_f64() * 1000.0
}

fn fit_width(img: &DynamicImage, width: u32) -> DynamicImage {
    let (w, h) = (img.width(), img.height());
    if w <= width {
        return img.clone();
    }
    let height = ((h as f64) * (width as f64) / (w as f64)).round().max(1.0) as u32;
    img.resize_exact(width, height, FilterType::CatmullRom)
}

fn avif(img: &DynamicImage, quality: u8, speed: u8) -> Vec<u8> {
    let mut out = Vec::new();
    AvifEncoder::new_with_speed_quality(&mut out, speed, quality)
        .write_image(img.as_bytes(), img.width(), img.height(), img.color().into())
        .unwrap();
    out
}

fn simd_resize(img: &image::RgbImage, width: u32) -> Vec<u8> {
    use fast_image_resize as fr;
    let height = ((img.height() as f64) * (width as f64) / (img.width() as f64)).round() as u32;
    let src = fr::images::ImageRef::new(img.width(), img.height(), img.as_raw(), fr::PixelType::U8x3)
        .unwrap();
    let mut dst = fr::images::Image::new(width, height, fr::PixelType::U8x3);
    let mut resizer = fr::Resizer::new();
    resizer
        .resize(
            &src,
            &mut dst,
            &fr::ResizeOptions::new().resize_alg(fr::ResizeAlg::Convolution(fr::FilterType::CatmullRom)),
        )
        .unwrap();
    dst.into_vec()
}

fn main() {
    let path = std::env::args().nth(1).expect("укажите путь к картинке");
    let data = std::fs::read(&path).unwrap();

    let t = Instant::now();
    let img = image::load_from_memory(&data).unwrap();
    println!("исходник: {}x{}, {} КБ", img.width(), img.height(), data.len() / 1024);
    println!("декодирование:            {:8.1} мс", ms(t));

    let rgb = DynamicImage::ImageRgb8(img.to_rgb8());

    let t = Instant::now();
    let medium = fit_width(&rgb, 1920);
    println!("уменьшение до 1920 (image): {:6.1} мс", ms(t));

    let t = Instant::now();
    let simd = simd_resize(rgb.as_rgb8().unwrap(), 1920);
    println!("уменьшение до 1920 (SIMD):  {:6.1} мс  ({} байт)", ms(t), simd.len());

    let t = Instant::now();
    let w = webp::Encoder::from_image(&medium).unwrap().encode(80.0).to_vec();
    println!("webp 1920:                {:8.1} мс  ({} КБ)", ms(t), w.len() / 1024);

    for speed in 6u8..=10 {
        // Лучшее из трёх: меньше шума от фоновых задач
        let (mut best, mut size) = (f64::MAX, 0);
        for _ in 0..3 {
            let t = Instant::now();
            size = avif(&medium, 60, speed).len();
            best = best.min(ms(t));
        }
        println!("AVIF 1920, speed {speed:>2}:       {best:8.1} мс  ({} КБ)", size / 1024);
    }

    // Весь конвейер как в images::encode: 3 ширины × (webp + AVIF) + small, параллельно
    let t = Instant::now();
    std::thread::scope(|s| {
        let small = s.spawn(|| {
            let sq = rgb.resize_to_fill(320, 320, FilterType::CatmullRom);
            let _ = webp::Encoder::from_image(&sq).unwrap().encode(60.0).to_vec();
            let _ = avif(&sq, 50, 7);
        });
        let jobs: Vec<_> = [1920u32, 960, 480]
            .into_iter()
            .map(|w| {
                let m = &medium;
                s.spawn(move || {
                    let img = fit_width(m, w);
                    let _ = webp::Encoder::from_image(&img).unwrap().encode(80.0).to_vec();
                    let _ = avif(&img, 60, 7);
                })
            })
            .collect();
        for j in jobs {
            j.join().unwrap();
        }
        small.join().unwrap();
    });
    println!("ВЕСЬ конвейер (как в сервисе): {:5.1} мс", ms(t));
}
