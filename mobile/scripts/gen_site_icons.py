"""Иконки сайта (client/public/icons/*.svg) -> SiteIconsData.kt: те же файлы встраиваются в приложение.

Запуск из корня репозитория: python mobile/scripts/gen_site_icons.py
"""
import pathlib
import re

root = pathlib.Path(__file__).resolve().parents[2]
src = root / "client" / "public" / "icons"
out = root / "mobile" / "shared" / "src" / "commonMain" / "kotlin" / "ru" / "anidale" / "app" / "SiteIconsData.kt"

lines = [
    "// Сгенерировано mobile/scripts/gen_site_icons.py из client/public/icons — не править руками.",
    "package ru.anidale.app",
    "",
    "internal val SiteSvg: Map<String, String> = mapOf(",
]
for f in sorted(src.glob("*.svg")):
    name = re.sub(r"[^a-z0-9_]", "_", f.stem.lower()).strip("_")
    svg = f.read_text(encoding="utf-8")
    # Служебные пустые группы SVGRepo и переводы строк не нужны
    svg = re.sub(r"<g id=\"SVGRepo_(bgCarrier|tracerCarrier)\"[^>]*>\s*</g>", "", svg)
    svg = re.sub(r"\s+", " ", svg).strip()
    if '"""' in svg or "$" in svg:
        raise SystemExit("нельзя встроить " + f.name)
    lines.append(f'    "{name}" to """{svg}""",')
lines.append(")")
out.write_text("\n".join(lines) + "\n", encoding="utf-8")
print("icons:", len(lines) - 5, "->", out)
