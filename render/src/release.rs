//! Релиз аниме (/anime/<id>) и страница серии (/watch/<id>?episode=N): серверная версия на Dioxus.
//!
//! Главное для поисковиков и превью — название, описание и ссылки на серии; плеер и прогресс
//! просмотра здесь не нужны, их показывает React после загрузки.

use dioxus::prelude::*;

use crate::pb::ReleaseCard;

const STYLE: &str = r#"
.ssr-release{max-width:960px;margin:24px auto;padding:0 16px;color:var(--text,#111);font:15px/1.55 system-ui,-apple-system,"Segoe UI",sans-serif}
.ssr-release a{color:inherit}
.ssr-back{display:inline-block;margin-bottom:12px;font-size:14px;opacity:.7;text-decoration:none}
.ssr-release-top{display:flex;gap:20px;align-items:flex-start}
.ssr-poster{flex:none;width:200px;aspect-ratio:2/3;object-fit:cover;border-radius:14px;background:rgba(127,127,127,.15)}
.ssr-release h1{margin:0 0 4px;font-size:26px;line-height:1.2}
.ssr-original{margin:0 0 10px;opacity:.6}
.ssr-facts,.ssr-genres{display:flex;flex-wrap:wrap;gap:6px;margin:0 0 10px;padding:0;list-style:none}
.ssr-facts li,.ssr-genres li{padding:2px 10px;border-radius:999px;background:rgba(127,127,127,.14);font-size:13px}
.ssr-desc{margin:0 0 16px;white-space:pre-line}
.ssr-release h2{margin:18px 0 8px;font-size:18px}
.ssr-episodes{display:grid;grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:8px;margin:0;padding:0;list-style:none}
.ssr-episodes a{display:block;padding:10px 12px;border-radius:12px;background:rgba(127,127,127,.12);text-decoration:none}
.ssr-episodes .ssr-current a{outline:2px solid var(--accent,#c7332c)}
.ssr-ep-meta{display:block;font-size:12px;opacity:.6}
@media (max-width:600px){.ssr-release-top{flex-direction:column}.ssr-poster{width:160px}}
"#;

#[component]
fn ReleaseView(card: ReleaseCard) -> Element {
    let watching = card.current_episode > 0;
    let heading = if watching {
        format!("{} — Эпизод {}", card.title, card.current_episode)
    } else {
        card.title.clone()
    };
    // На странице серии описание серии (если есть) важнее описания релиза
    let description = if watching && !card.episode_description.is_empty() {
        card.episode_description.clone()
    } else {
        card.description.clone()
    };
    rsx! {
        style { dangerous_inner_html: STYLE }
        article { class: "ssr-release", "data-ssr": "release", "data-release-id": "{card.id}",
            if watching {
                a { class: "ssr-back", href: "{card.release_url}", "← Страница релиза" }
            }
            div { class: "ssr-release-top",
                if !card.poster_url.is_empty() {
                    img { class: "ssr-poster", src: "{card.poster_url}", alt: "Постер: {card.title}", width: "200", height: "300" }
                }
                div {
                    h1 { "{heading}" }
                    if !card.original_title.is_empty() {
                        p { class: "ssr-original", "{card.original_title}" }
                    }
                    if !card.facts.is_empty() {
                        ul { class: "ssr-facts",
                            for fact in card.facts.iter() { li { "{fact}" } }
                        }
                    }
                    if !card.genres.is_empty() {
                        ul { class: "ssr-genres", "aria-label": "Жанры",
                            for genre in card.genres.iter() { li { "{genre}" } }
                        }
                    }
                    if !description.is_empty() {
                        p { class: "ssr-desc", "{description}" }
                    }
                }
            }
            if !card.episodes.is_empty() {
                h2 { "Серии" }
                ol { class: "ssr-episodes",
                    for ep in card.episodes.iter() {
                        li { class: if ep.number == card.current_episode { "ssr-current" },
                            a { href: "{ep.url}",
                                "Эпизод {ep.number}"
                                if !ep.title.is_empty() { ": {ep.title}" }
                                if !ep.duration.is_empty() {
                                    span { class: "ssr-ep-meta", "{ep.duration}" }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

pub fn render(card: ReleaseCard) -> String {
    let mut dom = VirtualDom::new_with_props(ReleaseView, ReleaseViewProps { card });
    dom.rebuild_in_place();
    dioxus_ssr::render(&dom)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::pb::EpisodeLink;

    fn card(current: i32) -> ReleaseCard {
        ReleaseCard {
            id: 3,
            title: "Во всеоружии".into(),
            original_title: "Armed".into(),
            description: "Описание <b>релиза</b>".into(),
            poster_url: "https://cdn.test/p.webp".into(),
            facts: vec!["2026".into(), "ТВ".into()],
            genres: vec!["Фэнтези".into()],
            episodes: (1..=3)
                .map(|n| EpisodeLink { number: n, title: String::new(), url: format!("/watch/3?episode={n}"), duration: "23:42".into() })
                .collect(),
            current_episode: current,
            episode_description: String::new(),
            release_url: "/anime/3".into(),
        }
    }

    #[test]
    fn release_page() {
        let html = render(card(0));
        assert!(html.contains("<h1>Во всеоружии</h1>"), "{html}");
        assert!(!html.contains(r#"class="ssr-back""#), "на странице релиза нет ссылки назад");
        assert!(html.contains(r#"href="/watch/3?episode=2""#), "{html}");
        assert!(html.contains("&#60;b&#62;"), "описание экранируется: {html}");
    }

    #[test]
    fn watch_page_marks_current_episode() {
        let html = render(card(2));
        assert!(html.contains("Во всеоружии — Эпизод 2"), "{html}");
        assert!(html.contains(r#"class="ssr-back""#));
        assert_eq!(html.matches(r#"class="ssr-current""#).count(), 1, "{html}");
    }
}
