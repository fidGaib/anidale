//! Карточка поста для ссылки /feed?post=<id>: компонент Dioxus, отрисованный в строку на сервере.
//!
//! Это не копия React-интерфейса, а его лёгкая «серверная» версия: её видят боты соцсетей и поисковиков
//! и человек, пока грузится JavaScript. Тексты экранирует Dioxus.

use dioxus::prelude::*;

use crate::pb::PostCard;

/// Стили карточки: свои классы с приставкой ssr-, цвета — из переменных сайта с запасными значениями
/// (до загрузки CSS приложения переменных ещё нет).
const STYLE: &str = r#"
.ssr-post{max-width:640px;margin:24px auto;padding:16px 18px;border-radius:16px;background:var(--background-playground,#fff);color:var(--text,#111);font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;box-shadow:0 1px 3px rgba(0,0,0,.08)}
.ssr-post a{color:inherit;text-decoration:none}
.ssr-head{display:flex;align-items:center;gap:10px;margin-bottom:10px}
.ssr-avatar{width:44px;height:44px;border-radius:50%;object-fit:cover;background:#ddd}
.ssr-author{font-weight:600}
.ssr-date{display:block;font-size:13px;opacity:.6}
.ssr-text{margin:0 0 10px;white-space:normal;overflow-wrap:anywhere}
.ssr-images{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:4px;margin:0 0 10px}
.ssr-images img{width:100%;height:360px;object-fit:cover;border-radius:10px;display:block;background:rgba(127,127,127,.12)}
.ssr-images img:only-child{height:auto;max-height:560px;object-fit:contain}
.ssr-attach{margin:0 0 10px;font-size:14px;opacity:.75}
.ssr-article{display:block;margin:0 0 10px;padding:10px 12px;border-radius:10px;background:rgba(127,127,127,.12);font-weight:600}
.ssr-stats{display:flex;flex-wrap:wrap;gap:14px;font-size:14px;opacity:.7}
.ssr-open{margin-left:auto;color:var(--accent,#c7332c)!important;opacity:1;font-weight:600}
"#;

/// Склонение по числу: 1 видео, 2 видео… / 1 трек, 2 трека, 5 треков.
fn plural<'a>(n: i32, one: &'a str, few: &'a str, many: &'a str) -> &'a str {
    let (n10, n100) = (n % 10, n % 100);
    if n10 == 1 && n100 != 11 {
        one
    } else if (2..=4).contains(&n10) && !(12..=14).contains(&n100) {
        few
    } else {
        many
    }
}

#[component]
fn PostView(card: PostCard) -> Element {
    // Абзацы — по переводам строк; пустой текст — без абзаца
    let lines: Vec<String> = card.text.lines().map(str::to_owned).collect();
    let mut attach = Vec::new();
    if card.videos > 0 {
        attach.push(format!("{} {}", card.videos, plural(card.videos, "видео", "видео", "видео")));
    }
    if card.tracks > 0 {
        attach.push(format!("{} {}", card.tracks, plural(card.tracks, "трек", "трека", "треков")));
    }
    rsx! {
        style { dangerous_inner_html: STYLE }
        article { class: "ssr-post", "data-ssr": "post", "data-post-id": "{card.id}",
            header { class: "ssr-head",
                a { href: "{card.author_url}",
                    img { class: "ssr-avatar", src: "{card.avatar_url}", alt: "", width: "44", height: "44" }
                }
                div {
                    a { class: "ssr-author", href: "{card.author_url}", "{card.author}" }
                    time { class: "ssr-date", datetime: "{card.date_iso}", "{card.date_label}" }
                }
            }
            if !lines.is_empty() {
                p { class: "ssr-text",
                    for (i, line) in lines.iter().enumerate() {
                        if i > 0 { br {} }
                        "{line}"
                    }
                }
            }
            if !card.images.is_empty() {
                div { class: "ssr-images",
                    for img in card.images.iter() {
                        img {
                            class: if img.vertical { "ssr-vertical" },
                            src: "{img.url}",
                            alt: "",
                            loading: "lazy",
                        }
                    }
                }
            }
            if !card.article_title.is_empty() {
                a { class: "ssr-article", href: "{card.article_url}", "Статья: {card.article_title}" }
            }
            if !attach.is_empty() {
                p { class: "ssr-attach", "Во вложении: {attach.join(\", \")}" }
            }
            footer { class: "ssr-stats",
                span { title: "Нравится", "♥ {card.likes}" }
                span { title: "Комментарии", "💬 {card.comments}" }
                span { title: "Репосты", "↻ {card.reposts}" }
                span { title: "Просмотры", "👁 {card.views}" }
                a { class: "ssr-open", href: "{card.url}", "Открыть на AniDale" }
            }
        }
    }
}

/// HTML карточки поста.
pub fn render(card: PostCard) -> String {
    let mut dom = VirtualDom::new_with_props(PostView, PostViewProps { card });
    dom.rebuild_in_place();
    dioxus_ssr::render(&dom)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::pb::Image;

    pub(super) fn card() -> PostCard {
        PostCard {
            id: 7,
            author: "Kirito".into(),
            author_url: "/profile/1".into(),
            avatar_url: "https://cdn.test/a.webp".into(),
            text: "первая строка\n<script>alert(1)</script>".into(),
            date_iso: "2026-11-22T10:00:00Z".into(),
            date_label: "22 ноября 2026".into(),
            images: vec![Image { url: "/storage/posts/aa/b.webp".into(), vertical: true }],
            likes: 3,
            comments: 1,
            views: 40,
            reposts: 0,
            videos: 2,
            tracks: 5,
            article_title: String::new(),
            article_url: String::new(),
            url: "/feed?post=7".into(),
        }
    }

    #[test]
    fn renders_post_and_escapes_text() {
        let html = render(card());
        assert!(html.contains(r#"data-post-id="7""#), "{html}");
        assert!(html.contains("Kirito"));
        assert!(html.contains("первая строка<br"), "{html}");
        assert!(!html.contains("<script>"), "текст должен экранироваться: {html}");
        assert!(html.contains("&#60;script&#62;"), "{html}");
        assert!(html.contains("/storage/posts/aa/b.webp"));
        assert!(html.contains("ssr-vertical"));
        assert!(html.contains("2 видео, 5 треков"), "{html}");
        assert!(!html.contains(r#"class="ssr-article""#), "без статьи блока нет");
    }

    #[test]
    fn plural_forms() {
        assert_eq!(plural(1, "трек", "трека", "треков"), "трек");
        assert_eq!(plural(3, "трек", "трека", "треков"), "трека");
        assert_eq!(plural(11, "трек", "трека", "треков"), "треков");
        assert_eq!(plural(22, "трек", "трека", "треков"), "трека");
    }
}
