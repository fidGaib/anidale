//! Опенинг и эндинг: самый длинный кусок звука, который повторяется в двух сериях одного релиза.
//!
//! Звук начала (первые 10 минут) и конца (последние 6 минут) серии переводится в моно 8 кГц и режется
//! на кадры по 256 мс с шагом 128 мс. Отпечаток кадра — 32 бита: растёт ли разница энергий соседних
//! полос по сравнению с предыдущим кадром (схема Haitsma–Kalker). Одинаковая музыка даёт почти
//! одинаковые биты даже под другой громкостью и сжатием, а случайные кадры совпадают редко.
//! Дальше перебираем все сдвиги между сериями и ищем самую длинную диагональ совпадений.

use std::path::{Path, PathBuf};
use std::time::Duration;

use crate::hls::parse_source;
use crate::storage;
use crate::video::{failed, Tools, VideoError};

const RATE: usize = 8000;
const WINDOW: usize = 2048;
const HOP: usize = 1024;
const BANDS: usize = 33;
/// Кадры совпали, если отличаются не больше чем этим числом бит из 32.
const MAX_BITS: u32 = 10;
/// Сколько несовпавших кадров подряд прощаем внутри куска (около 2 секунд).
const MAX_GAP: usize = 16;
/// Короче — не опенинг, а случайный повтор (звук логотипа, короткая фраза).
const MIN_SECONDS: f64 = 20.0;
const MAX_SECONDS: f64 = 200.0;
const HEAD_SECONDS: f64 = 600.0;
const TAIL_SECONDS: f64 = 360.0;

fn secs(frames: usize) -> f64 {
    (frames * HOP) as f64 / RATE as f64
}

/// Отпечатки кадров по звуку s16le моно 8 кГц.
pub fn fingerprints(samples: &[i16]) -> Vec<u32> {
    if samples.len() < WINDOW {
        return Vec::new();
    }
    // Полосы в логарифмической шкале 300–3000 Гц: там голос и основная музыка
    let freqs: Vec<f64> = (0..=BANDS)
        .map(|i| 300.0 * (10f64).powf(i as f64 / BANDS as f64))
        .collect();
    let coeffs: Vec<f64> = freqs
        .iter()
        .map(|f| 2.0 * (2.0 * std::f64::consts::PI * f / RATE as f64).cos())
        .collect();
    let hann: Vec<f64> = (0..WINDOW)
        .map(|n| 0.5 - 0.5 * (2.0 * std::f64::consts::PI * n as f64 / (WINDOW - 1) as f64).cos())
        .collect();
    let frames = (samples.len() - WINDOW) / HOP + 1;
    let mut prev: Option<Vec<f64>> = None;
    let mut out = Vec::with_capacity(frames);
    let mut windowed = vec![0f64; WINDOW];
    for f in 0..frames {
        let chunk = &samples[f * HOP..f * HOP + WINDOW];
        for (w, (s, h)) in windowed.iter_mut().zip(chunk.iter().zip(&hann)) {
            *w = f64::from(*s) * h;
        }
        // Алгоритм Гёрцеля: энергия на одной частоте без полного БПФ
        let energy: Vec<f64> = coeffs
            .iter()
            .map(|c| {
                let (mut s1, mut s2) = (0f64, 0f64);
                for x in &windowed {
                    let s0 = x + c * s1 - s2;
                    s2 = s1;
                    s1 = s0;
                }
                (s1 * s1 + s2 * s2 - c * s1 * s2).max(1e-9).ln()
            })
            .collect();
        if let Some(p) = &prev {
            let mut bits = 0u32;
            for b in 0..BANDS - 1 {
                let now = energy[b] - energy[b + 1];
                let before = p[b] - p[b + 1];
                if now - before > 0.0 {
                    bits |= 1 << b;
                }
            }
            out.push(bits);
        } else {
            out.push(0);
        }
        prev = Some(energy);
    }
    out
}

/// Допуски поиска: сколько кадров подряд может не совпасть и какая доля кадров должна совпасть.
#[derive(Clone, Copy)]
pub struct Tolerance {
    pub gap: usize,
    pub min_share: f64,
}

/// Опенинг идёт чистой музыкой: строгие допуски.
pub const OPENING: Tolerance = Tolerance {
    gap: MAX_GAP,
    min_share: 0.66,
};
/// Эндинг часто начинается поверх последней сцены с репликами, а титры прерываются превью:
/// прощаем паузы до 6 секунд и совпадение хотя бы трети кадров.
pub const ENDING: Tolerance = Tolerance {
    gap: 48,
    min_share: 0.33,
};

/// Самый длинный общий кусок: (начало в a, начало в b, длина) в кадрах.
pub fn longest_common(a: &[u32], b: &[u32]) -> Option<(usize, usize, usize)> {
    longest_common_with(a, b, OPENING)
}

pub fn longest_common_with(a: &[u32], b: &[u32], tol: Tolerance) -> Option<(usize, usize, usize)> {
    let max_frames = (MAX_SECONDS * RATE as f64 / HOP as f64) as usize;
    let mut best: Option<(usize, usize, usize)> = None;
    let (na, nb) = (a.len() as isize, b.len() as isize);
    for shift in -(nb - 1)..na {
        // i в a, j = i - shift в b
        let i0 = shift.max(0) as usize;
        let i1 = (nb + shift).min(na) as usize;
        let mut start: Option<usize> = None;
        let mut last = 0usize;
        let mut matched = 0usize;
        let close = |start: usize, last: usize, matched: usize, best: &mut Option<(usize, usize, usize)>| {
            let len = last - start + 1;
            let share = matched as f64 / len as f64;
            if share >= tol.min_share && len <= max_frames && best.is_none_or(|(_, _, l)| len > l) {
                *best = Some((start, (start as isize - shift) as usize, len));
            }
        };
        for i in i0..i1 {
            let j = (i as isize - shift) as usize;
            if (a[i] ^ b[j]).count_ones() <= MAX_BITS {
                if start.is_none() {
                    start = Some(i);
                    matched = 0;
                }
                last = i;
                matched += 1;
            } else if let Some(s) = start {
                if i - last > tol.gap {
                    close(s, last, matched, &mut best);
                    start = None;
                }
            }
        }
        if let Some(s) = start {
            close(s, last, matched, &mut best);
        }
    }
    best.filter(|(_, _, len)| {
        let s = secs(*len);
        (MIN_SECONDS..=MAX_SECONDS).contains(&s)
    })
}

/// Отметки серии в секундах; 0 и 0 — не нашлось.
#[derive(Debug, Default, Clone, Copy, PartialEq)]
pub struct Marks {
    pub opening_start: f64,
    pub opening_end: f64,
    pub ending_start: f64,
    pub ending_end: f64,
}

impl Tools {
    /// Звук куска серии: моно 8 кГц. Берём оригинальную (японскую) дорожку, если есть: на ней
    /// опенинг не перекрыт голосом озвучки.
    async fn samples(&self, source: &Path, track: usize, from: f64, len: f64) -> Result<Vec<i16>, VideoError> {
        let dir = std::env::temp_dir();
        let out = dir.join(format!("repeats-{}.raw", uuid::Uuid::new_v4()));
        let args = vec![
            "-v".into(),
            "error".into(),
            "-y".into(),
            "-ss".into(),
            format!("{from:.3}"),
            "-t".into(),
            format!("{len:.3}"),
            "-i".into(),
            source.to_string_lossy().into_owned(),
            "-map".into(),
            format!("0:a:{track}"),
            "-ac".into(),
            "1".into(),
            "-ar".into(),
            RATE.to_string(),
            "-f".into(),
            "s16le".into(),
            out.to_string_lossy().into_owned(),
        ];
        let result = self.ffmpeg(args, Duration::from_secs(300)).await;
        let bytes = std::fs::read(&out);
        let _ = std::fs::remove_file(&out);
        result?;
        let bytes = bytes.map_err(|e| failed(e.to_string()))?;
        Ok(bytes
            .chunks_exact(2)
            .map(|c| i16::from_le_bytes([c[0], c[1]]))
            .collect())
    }

    async fn audio_info(&self, source: &Path) -> Result<(usize, f64), VideoError> {
        let json = self.probe_json(source).await?;
        let info = parse_source(&json).ok_or_else(|| VideoError::Rejected("В файле нет видеодорожки".into()))?;
        if info.audio.is_empty() {
            return Err(VideoError::Rejected("В файле нет звука".into()));
        }
        let track = info
            .audio
            .iter()
            .find(|t| t.language == "ja")
            .map_or(0, |t| t.index);
        Ok((track, info.duration))
    }

    /// Опенинг и эндинг серии `source` по совпадению с серией `other` того же релиза.
    pub async fn find_repeats(&self, root: &Path, source: &str, other: &str) -> Result<Marks, VideoError> {
        // Серии, уже отправленные в бакет S3, ffmpeg читает по публичному адресу (STORAGE_PUBLIC_URL):
        // нужна только пара минут звука в начале и в конце
        let public = std::env::var("STORAGE_PUBLIC_URL").ok().filter(|u| !u.trim().is_empty());
        let resolve = |key: &str| {
            let local = storage::resolve(root, key).ok_or_else(|| VideoError::Rejected("Файл серии не найден".into()))?;
            if local.is_file() {
                return Ok(local);
            }
            match &public {
                Some(base) => Ok(PathBuf::from(format!("{}/{key}", base.trim_end_matches('/')))),
                None => Err(VideoError::Rejected("Файл серии не найден".into())),
            }
        };
        let (a, b) = (resolve(source)?, resolve(other)?);
        let (track_a, dur_a) = self.audio_info(&a).await?;
        let (track_b, dur_b) = self.audio_info(&b).await?;
        let mut marks = Marks::default();

        let head = |d: f64| HEAD_SECONDS.min(d / 2.0);
        let fa = fingerprints(&self.samples(&a, track_a, 0.0, head(dur_a)).await?);
        let fb = fingerprints(&self.samples(&b, track_b, 0.0, head(dur_b)).await?);
        if let Some((start, _, len)) = longest_common(&fa, &fb) {
            marks.opening_start = secs(start);
            marks.opening_end = secs(start + len) + WINDOW as f64 / RATE as f64 - secs(1);
        }

        let tail = |d: f64| TAIL_SECONDS.min(d / 2.0);
        let (from_a, from_b) = (dur_a - tail(dur_a), dur_b - tail(dur_b));
        let fa = fingerprints(&self.samples(&a, track_a, from_a, tail(dur_a)).await?);
        let fb = fingerprints(&self.samples(&b, track_b, from_b, tail(dur_b)).await?);
        if let Some((start, _, len)) = longest_common_with(&fa, &fb, ENDING) {
            marks.ending_start = from_a + secs(start);
            marks.ending_end = (from_a + secs(start + len) + WINDOW as f64 / RATE as f64 - secs(1)).min(dur_a);
        }
        Ok(marks)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Псевдослучайный «шум» и «музыка»: повторяемая последовательность тонов.
    fn noise(seed: u64, len: usize) -> Vec<i16> {
        let mut x = seed;
        (0..len)
            .map(|_| {
                x ^= x << 13;
                x ^= x >> 7;
                x ^= x << 17;
                (x % 16000) as i16 - 8000
            })
            .collect()
    }

    fn melody(len: usize) -> Vec<i16> {
        (0..len)
            .map(|n| {
                let note = 300.0 + 150.0 * ((n / 2000) % 12) as f64;
                let t = n as f64 / RATE as f64;
                (6000.0 * (2.0 * std::f64::consts::PI * note * t).sin()
                    + 3000.0 * (2.0 * std::f64::consts::PI * note * 1.5 * t).sin()) as i16
            })
            .collect()
    }

    #[test]
    fn finds_shared_opening() {
        let song = melody(RATE * 40);
        // Серия A: 10 с шума, песня, шум. Серия B: 25 с другого шума, та же песня, шум
        let a: Vec<i16> = [noise(1, RATE * 10), song.clone(), noise(2, RATE * 20)].concat();
        let b: Vec<i16> = [noise(3, RATE * 25), song, noise(4, RATE * 15)].concat();
        let (start_a, start_b, len) = longest_common(&fingerprints(&a), &fingerprints(&b)).expect("опенинг найден");
        assert!((secs(start_a) - 10.0).abs() < 1.0, "начало в A: {}", secs(start_a));
        assert!((secs(start_b) - 25.0).abs() < 1.0, "начало в B: {}", secs(start_b));
        assert!((secs(len) - 40.0).abs() < 3.0, "длина: {}", secs(len));
    }

    #[test]
    fn ignores_unrelated_audio() {
        let a = noise(5, RATE * 60);
        let b = noise(6, RATE * 60);
        assert_eq!(longest_common(&fingerprints(&a), &fingerprints(&b)), None);
    }
}
