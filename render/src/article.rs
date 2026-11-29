//! Статья (/article/<id>): серверная версия на Dioxus — заголовок, автор, обложка и блоки текста.

use dioxus::prelude::*;

use crate::pb::{ArticleCard, Block};

const STYLE: &str = r#"
.ssr-article-page{max-width:720px;margin:24px auto;padding:0 16px;color:var(--text,#111);font:17px/1.65 Georgia,"Times New Roman",serif}
.ssr-article-page a{color:inherit;text-decoration:none}
.ssr-article-page h1{margin:0 0 12px;font:700 30px/1.2 system-ui,-apple-system,"Segoe UI",sans-serif}
.ssr-byline{display:flex;align-items:center;gap:10px;margin-bottom:18px;font:14px/1.4 system-ui,sans-serif}
.ssr-byline img{width:36px;height:36px;border-radius:50%;object-fit:cover}
.ssr-byline time{display:block;opacity:.6;font-size:13px}
.ssr-cover{width:100%;max-height:420px;object-fit:cover;border-radius:14px;margin:0 0 18px}
.ssr-article-page h2{margin:24px 0 8px;font:700 22px/1.3 system-ui,sans-serif}
.ssr-article-page blockquote{margin:16px 0;padding:4px 0 4px 16px;border-left:3px solid var(--accent,#c7332c);font-style:italic}
.ssr-article-page figure{margin:18px 0}
.ssr-article-page figure img{width:100%;border-radius:12px}
.ssr-article-page figcaption{font:13px/1.4 system-ui,sans-serif;opacity:.6;text-align:center;margin-top:4px}
"#;

#[component]
fn BlockView(block: Block) -> Element {
    match block.r#type.as_str() {
        "h" => rsx! { h2 { "{block.text}" } },
        "quote" => rsx! { blockquote { "{block.text}" } },
        "list" => rsx! {
            ul { for item in block.items.iter() { li { "{item}" } } }
        },
        "image" if !block.image_url.is_empty() => rsx! {
            figure {
                img { src: "{block.image_url}", alt: "{block.caption}", loading: "lazy" }
                if !block.caption.is_empty() { figcaption { "{block.caption}" } }
            }
        },
        "image" => rsx! {},
        _ => rsx! { p { "{block.text}" } },
    }
}

#[component]
fn ArticleView(card: ArticleCard) -> Element {
    rsx! {
        style { dangerous_inner_html: STYLE }
        article { class: "ssr-article-page", "data-ssr": "article", "data-article-id": "{card.id}",
            h1 { "{card.title}" }
            div { class: "ssr-byline",
                if !card.avatar_url.is_empty() {
                    img { src: "{card.avatar_url}", alt: "", width: "36", height: "36" }
                }
                div {
                    a { href: "{card.author_url}", "{card.author}" }
                    time { datetime: "{card.date_iso}", "{card.date_label}" }
                }
            }
            if !card.cover_url.is_empty() {
                img { class: "ssr-cover", src: "{card.cover_url}", alt: "" }
            }
            for block in card.blocks.iter() {
                BlockView { block: block.clone() }
            }
        }
    }
}

pub fn render(card: ArticleCard) -> String {
    let mut dom = VirtualDom::new_with_props(ArticleView, ArticleViewProps { card });
    dom.rebuild_in_place();
    dioxus_ssr::render(&dom)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn block(kind: &str, text: &str) -> Block {
        Block { r#type: kind.into(), text: text.into(), ..Default::default() }
    }

    #[test]
    fn renders_blocks() {
        let card = ArticleCard {
            id: 9,
            title: "Обзор".into(),
            author: "Asuna".into(),
            author_url: "/profile/2".into(),
            blocks: vec![
                block("h", "Глава"),
                block("p", "текст <i>"),
                block("quote", "цитата"),
                Block { r#type: "list".into(), items: vec!["раз".into(), "два".into()], ..Default::default() },
                Block { r#type: "image".into(), image_url: "/storage/articles/a/b-960.webp".into(), caption: "кадр".into(), ..Default::default() },
                Block { r#type: "image".into(), ..Default::default() },
            ],
            ..Default::default()
        };
        let html = render(card);
        assert!(html.contains("<h1>Обзор</h1>"), "{html}");
        assert!(html.contains("<h2>Глава</h2>"));
        assert!(html.contains("<p>текст &#60;i&#62;</p>"), "{html}");
        assert!(html.contains("<blockquote>цитата</blockquote>"));
        assert!(html.contains("<li>раз</li><li>два</li>"), "{html}");
        assert!(html.contains("<figcaption>кадр</figcaption>"));
        assert_eq!(html.matches("<figure>").count(), 1, "картинка без адреса не выводится: {html}");
    }
}
