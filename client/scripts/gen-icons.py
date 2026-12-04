"""Единый набор иконок сайта и приложения: client/public/icons/*.svg.

Все иконки на одной сетке 24×24 с полями 2px, одной толщиной линии (1.8), скруглёнными концами и
цветом сайта — поэтому одинаковы по размеру, «весу» и стоят по центру. Имена файлов прежние, чтобы
не править разметку. После правки: python client/scripts/gen-icons.py, затем
python mobile/scripts/gen_site_icons.py (те же иконки в приложении).
"""
import pathlib

OUT = pathlib.Path(__file__).resolve().parents[1] / "public" / "icons"
COLOR = "#a52a2a"
STROKE = 1.8


def circle(cx, cy, r):
    return f'<circle cx="{cx}" cy="{cy}" r="{r}"/>'


def rect(x, y, w, h, rx=2):
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{rx}"/>'


def p(d):
    return f'<path d="{d}"/>'


def dot(cx, cy):
    # Точка — кружок, залитый цветом линии
    return f'<circle cx="{cx}" cy="{cy}" r="1.3" fill="{COLOR}" stroke="none"/>'


HEART = "M12 20.5s-7.5-4.6-9.3-9.4C1.5 7.8 3.6 4.5 7 4.5c2 0 3.3 1.1 5 3 1.7-1.9 3-3 5-3 3.4 0 5.5 3.3 4.3 6.6-1.8 4.8-9.3 9.4-9.3 9.4z"
BUBBLE = "M20.5 11.5c0 4.4-3.8 8-8.5 8-1.3 0-2.6-.3-3.7-.8L3.5 20l1.4-3.9C4 14.8 3.5 13.2 3.5 11.5c0-4.4 3.8-8 8.5-8s8.5 3.6 8.5 8z"
SPEAKER = "M4 9h4l5-4v14l-5-4H4z"
BOOKMARK = "M6.5 3.5h11v17l-5.5-4-5.5 4z"
PIN = "M9 3.5h6l-1 6 3.5 3.5h-11L10 9.5z"
BOX = rect(3, 4, 18, 4, 1) + p("M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8")

ICONS = {
    # Разделы
    "feed": p("M3.5 10.5 12 3.5l8.5 7") + p("M5.5 9v10.5h13V9") + p("M10 19.5v-5h4v5"),
    "manga": rect(3, 6.5, 18, 13, 2.5) + p("M8 3l4 3.5L16 3") + p("M10 11v5l4.5-2.5z"),
    "chat": p(BUBBLE) + p("M8.5 10.5h7M8.5 13.5h4.5"),
    "music": p("M9 17.5V6l11-2v11.5") + circle(6.5, 17.5, 2.5) + circle(17.5, 15.5, 2.5),
    "video": rect(3, 5, 18, 14, 3) + p("M10 9v6l5-3z"),
    "search": circle(11, 11, 6.5) + p("m16 16 4.5 4.5"),
    "menu": rect(3.5, 3.5, 7, 7, 1.5) + rect(13.5, 3.5, 7, 7, 1.5) + rect(3.5, 13.5, 7, 7, 1.5) + rect(13.5, 13.5, 7, 7, 1.5),
    "profile": circle(12, 12, 9) + circle(12, 10, 3) + p("M6.5 18.2c1.3-2 3.2-3 5.5-3s4.2 1 5.5 3"),
    "friends": circle(9, 8, 3.5) + p("M3 19.5c.6-3.4 3-5.5 6-5.5s5.4 2.1 6 5.5") + p("M15.5 4.8a3.5 3.5 0 0 1 0 6.4") + p("M17.5 14.3c1.9.7 3.1 2.6 3.5 5.2"),
    "groups": circle(12, 8, 3) + circle(5.5, 10, 2.2) + circle(18.5, 10, 2.2) + p("M7 19.5c.4-3 2.4-5 5-5s4.6 2 5 5") + p("M2.5 18c.3-2 1.4-3.3 3-3.7M21.5 18c-.3-2-1.4-3.3-3-3.7"),
    "settings": p("M4 7h9M17 7h3M4 17h3M11 17h9") + circle(15, 7, 2) + circle(9, 17, 2),
    "notification": p("M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 2h-15z") + p("M10 20.5a2.2 2.2 0 0 0 4 0"),
    "note": rect(5, 3.5, 14, 17, 2) + p("M9 8h6M9 12h6M9 16h3.5"),
    "arts": p("M12 3.5a8.5 8.5 0 1 0 0 17c1 0 1.5-.7 1.5-1.4 0-1.1-1-1.5-1-2.6 0-.8.6-1.5 1.5-1.5h2.2a4.3 4.3 0 0 0 4.3-4.3C20.5 6.9 16.7 3.5 12 3.5z") + dot(7.5, 11) + dot(10, 7.5) + dot(14.5, 7.5),
    # Действия
    "add_photo": p("M20.5 12.5v6a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2h7") + p("m3.5 16 4.5-4.5 4 4 2.5-2.5 6 6") + p("M18 2.5v6M15 5.5h6"),
    "plus": p("M12 5v14M5 12h14"),
    "chevron_down": p("m6 9 6 6 6-6"),
    "edit": p("M4 20h4L19.5 8.5l-4-4L4 16z") + p("m13.5 6.5 4 4"),
    "delete": p("M4 7h16M10 3.5h4M6 7l1 12.5a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1L18 7M10 11v6M14 11v6"),
    "close": p("m6 6 12 12M18 6 6 18"),
    "check": p("m5 12.5 4.5 4.5L19 7.5"),
    "select": rect(3.5, 3.5, 17, 17, 3) + p("m8 12.5 3 3 5-6"),
    "copy": rect(8.5, 8.5, 12, 12, 2) + p("M15.5 8.5v-3a2 2 0 0 0-2-2h-8a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h3"),
    "copy (2)": rect(8.5, 8.5, 12, 12, 2) + p("M15.5 8.5v-3a2 2 0 0 0-2-2h-8a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h3"),
    "forward": p("M14 5l6 6-6 6") + p("M20 11H11c-4.4 0-7 2.6-7 7v1"),
    "reply": p("M10 5 4 11l6 6") + p("M4 11h9c4.4 0 7 2.6 7 7v1"),
    "send": p("M21 3 10 14") + p("M21 3 14.5 21l-4.5-7-7-4.5z"),
    "like": p(HEART),
    "bookmark": p(BOOKMARK),
    "remove-bookmark": p(BOOKMARK) + p("M9.5 10h5"),
    "pin": p(PIN) + p("M12 13v7.5"),
    "unpin": p(PIN) + p("M12 13v7.5") + p("M3.5 3.5l17 17"),
    "archive": BOX + p("M10 12h4"),
    "unarchive": BOX + p("M12 17.5v-6M9.5 14 12 11.5l2.5 2.5"),
    "emoji": circle(12, 12, 8.5) + p("M8.5 14.5c.9 1.3 2.1 2 3.5 2s2.6-.7 3.5-2") + dot(9, 10) + dot(15, 10),
    "menu_post": dot(5.5, 12) + dot(12, 12) + dot(18.5, 12),
    "comm": p("M15.5 12a3.5 3.5 0 1 1-1-2.5V13a2 2 0 0 0 4 0v-1a6.5 6.5 0 1 0-2.6 5.2"),
    "fullscreen": p("M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5"),
    "logout": p("M14 4.5H6a1.5 1.5 0 0 0-1.5 1.5v12A1.5 1.5 0 0 0 6 19.5h8") + p("M10 12h10.5M17 8.5l3.5 3.5-3.5 3.5"),
    "sigin": p("M10 4.5h8a1.5 1.5 0 0 1 1.5 1.5v12a1.5 1.5 0 0 1-1.5 1.5h-8") + p("M3.5 12H14M10.5 8.5 14 12l-3.5 3.5"),
    "turn": p("M20.5 13.5A8.5 8.5 0 1 1 10.5 3.5a6.5 6.5 0 0 0 10 10z"),
    "unsubscribe_use": circle(9.5, 8, 3.5) + p("M3.5 19.5c.6-3.4 3-5.5 6-5.5s5.4 2.1 6 5.5") + p("M16 11h5"),
    "record": rect(9, 3, 6, 11, 3) + p("M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5v3.5"),
    # Меню «Создать» и профиль
    "story": rect(3.5, 3.5, 17, 17, 5) + circle(12, 12, 3.5) + dot(17, 7),
    "photo": rect(3.5, 4.5, 17, 15, 2.5) + circle(9, 9.5, 1.8) + p("m3.5 16.5 5-4.5 4 3.5 3-2.5 5 4"),
    "clip": rect(6, 2.5, 12, 19, 3) + p("M10.5 9.5v5l4-2.5z"),
    "poll": p("M5 20.5v-7M10 20.5V4M15 20.5v-10M20 20.5V8") ,
    "share": p("M12 3.5v11M8 7.5l4-4 4 4") + p("M8 11H6.5A1.5 1.5 0 0 0 5 12.5v6.5A1.5 1.5 0 0 0 6.5 20.5h11a1.5 1.5 0 0 0 1.5-1.5v-6.5a1.5 1.5 0 0 0-1.5-1.5H16"),
    "history": p("M3.5 12a8.5 8.5 0 1 0 2.5-6") + p("M3.5 3.5V8H8") + p("M12 7.5V12l3 2"),
    # Плеер
    "play": p("M7.5 5.2v13.6a.8.8 0 0 0 1.2.7l11-6.8a.8.8 0 0 0 0-1.4l-11-6.8a.8.8 0 0 0-1.2.7z"),
    "pause": rect(6, 5, 4, 14, 1.2) + rect(14, 5, 4, 14, 1.2),
    "skip_music": p("M5.5 5.5v13l9.5-6.5z") + p("M18.5 5v14"),
    "skip_music_rotate": p("M18.5 5.5v13L9 12z") + p("M5.5 5v14"),
    "mute": p(SPEAKER) + p("m16.5 9.5 5 5M21.5 9.5l-5 5"),
    "mute (2)": p(SPEAKER) + p("m16.5 9.5 5 5M21.5 9.5l-5 5"),
    "unmute": p(SPEAKER) + p("M16.5 8.5a5 5 0 0 1 0 7M19 6a8.5 8.5 0 0 1 0 12"),
}

HEAD = (
    f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" '
    f'stroke="{COLOR}" stroke-width="{STROKE}" stroke-linecap="round" stroke-linejoin="round">'
)

for name, body in ICONS.items():
    (OUT / f"{name}.svg").write_text(HEAD + body + "</svg>\n", encoding="utf-8")
missing = sorted(f.stem for f in OUT.glob("*.svg") if f.stem not in ICONS)
print("icons:", len(ICONS), "not redrawn:", missing)
