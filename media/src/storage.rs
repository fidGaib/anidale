//! Пути в хранилище. Go-сервер передаёт относительные пути, как их хранит база;
//! путь, который выходит за пределы хранилища, отклоняется.

use std::path::{Component, Path, PathBuf};

/// Полный путь к файлу хранилища или None, если путь абсолютный или поднимается выше корня.
pub fn resolve(root: &Path, rel: &str) -> Option<PathBuf> {
    let rel = Path::new(rel);
    if rel.as_os_str().is_empty() {
        return None;
    }
    let mut full = root.to_path_buf();
    for part in rel.components() {
        match part {
            Component::Normal(name) => full.push(name),
            Component::CurDir => {}
            _ => return None,
        }
    }
    Some(full)
}

/// Путь относительно хранилища со слешами, как его хранит база.
pub fn key(root: &Path, full: &Path) -> String {
    let rel = full.strip_prefix(root).unwrap_or(full);
    rel.components()
        .filter_map(|c| match c {
            Component::Normal(name) => Some(name.to_string_lossy().into_owned()),
            _ => None,
        })
        .collect::<Vec<_>>()
        .join("/")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stays_inside_root() {
        let root = Path::new("store");
        assert_eq!(
            resolve(root, "videos/ab/x.mp4"),
            Some(root.join("videos").join("ab").join("x.mp4"))
        );
        assert_eq!(resolve(root, "../secret"), None);
        assert_eq!(resolve(root, "a/../../b"), None);
        assert_eq!(resolve(root, ""), None);
        assert_eq!(
            key(root, &root.join("videos").join("x.mp4")),
            "videos/x.mp4"
        );
    }
}
