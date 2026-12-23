"""Эталон для замера: члены типов, число параметров, доступность — прямо из файла справки, без сервера.

python helpindex.py <каталог платформы или shcntx_ru.hbk> index.json
"""
import html
import io
import json
import re
import struct
import sys
import zipfile
from pathlib import Path

LINK = re.compile(r'href="v8help://(SyntaxHelper\w+)/([^"]+)"[^>]*>(.*?)</a>', re.S)
CHAPTER = re.compile(r'<p class="V8SH_chapter">(.*?)</p>', re.S)


def text(fragment):
    return html.unescape(re.sub(r"<[^>]+>", "", fragment)).replace("\xa0", " ").strip()


def names(title):
    """«Сортировать (Sort)» → («Сортировать», «Sort»)."""
    match = re.fullmatch(r"(.*?)\s*\((.*)\)", text(title), re.S)
    return (match[1], match[2]) if match else (text(title), "")


def open_help(path):
    path = Path(path)
    if path.is_dir():
        path = next(path.rglob("shcntx_ru.hbk"))
    data, best = path.read_bytes(), None
    # Внутри контейнера несколько архивов; страницы лежат в самом большом
    for match in re.finditer(b"PK\x05\x06", data):
        end = match.start()
        size, offset = struct.unpack("<II", data[end + 12:end + 20])
        start = end - size - offset
        if start >= 0 and data[start:start + 2] == b"PK":
            archive = zipfile.ZipFile(io.BytesIO(data[start:end + 22]))
            if best is None or len(archive.namelist()) > len(best.namelist()):
                best = archive
    if best is None:
        raise SystemExit(f"В файле {path} нет страниц справки")
    return best


def types_after(fragment):
    """Типы из «Тип: А, Б.»; None — произвольный или неизвестный."""
    match = re.search(r"Тип:(.*?)(?:<br>|<p|<div|$)", fragment, re.S)
    if not match:
        return None
    result = [key.removesuffix(".html") if kind == "SyntaxHelperContext" else "=" + text(name) for kind, key, name in LINK.findall(match[1])]
    return None if not result or "Произвольный" in text(match[1]) else result


def item_types(fragment):
    """Тип результата; у массива добавляется «[]тип элемента», если справка его называет."""
    result = types_after(fragment)
    if result and len(result) == 1 and result[0].endswith("/Array"):
        rest = fragment.split("<br>", 1)[-1]
        linked = [key.removesuffix(".html") for kind, key, _ in LINK.findall(rest) if kind == "SyntaxHelperContext"]
        if linked:
            result.append("[]" + linked[0])
    return result


def chapters(page):
    parts = CHAPTER.split(page)
    return parts[0], [(text(parts[i]).rstrip(":").strip(), parts[i + 1]) for i in range(1, len(parts), 2)]


def variants(sections):
    """[минимум, максимум, [номера обязательных]] для каждого варианта синтаксиса; максимум -1 — сколько угодно."""
    result = []
    for name, body in sections:
        if name == "Синтаксис":
            call = text(body)
            inside = call[call.find("(") + 1:call.rfind(")")] if "(" in call else ""
            count = len(re.findall(r"<[^<>]*(?:<[^<>]*>[^<>]*)*>", inside))
            endless = bool(re.search(r"\.\.\.|…|\d\s*-\s*<?\w*\d|N>|N\b", inside))
            result.append([0, -1 if endless else count, []])
        elif name == "Параметры" and result:
            flags = ["(обязательный)" in text(rubric) for rubric in re.findall(r'<div class="V8SH_rubric">(.*?)</div>', body, re.S)]
            last = result[-1]
            last[2] = [i for i, required in enumerate(flags) if required]
            last[0] = max(last[2], default=-1) + 1
            if last[1] >= 0:
                last[1] = max(last[1], len(flags))
    return result


def build(path):
    archive = open_help(path)
    types, pages = {}, {}
    for name in archive.namelist():
        if name.endswith(".html") and name.startswith("objects/"):
            pages[name.removesuffix(".html")] = archive.read(name).decode("utf-8-sig", "replace")
    members = []
    for key, page in pages.items():
        owner = re.fullmatch(r"(.+)/(methods|properties|events|ctors)/(?:.*/)?[^/]+", key)
        if owner:
            members.append((owner[1], owner[2], page))
            continue
        head, sections = chapters(page)
        title = re.search(r'<h1 class="V8SH_pagetitle">(.*?)</h1>', head, re.S)
        if title:
            ru, en = names(title[1])
            body = dict(reversed(sections))
            types[key] = {
                "name": ru, "en": en, "enum": "Значения" in body, "members": {}, "ctors": [],
                "element": types_after("Тип:" + body["Элементы коллекции"].split("<br>")[0]) if "Элементы коллекции" in body else None,
                "where": text(body.get("Доступность", "")).split(".")[0].lower(),
            }
            # У части перечислений ссылки на значения есть, а самих страниц в справке нет
            for value in re.split(r"<br>|</p>|</li>|\n", body.get("Значения", "")):
                ru, en = names(value)
                if en and re.fullmatch(r"\w+", ru):
                    item = {"name": ru, "kind": "p", "args": [], "types": None, "where": "", "old": False}
                    types[key]["members"].update({ru.lower(): item, en.lower(): item})
    types["objects/Global context"] = {"name": "ГлобальныйКонтекст", "en": "", "enum": False, "members": {}, "ctors": [], "element": None, "where": ""}
    for owner, kind, page in members:
        if owner not in types:
            continue
        head, sections = chapters(page)
        body = dict(reversed(sections))
        if kind == "ctors":
            types[owner]["ctors"] += variants(sections)
            continue
        heading = re.search(r'<p class="V8SH_heading">(.*?)</p>', head, re.S)
        if not heading:
            continue
        ru, en = names(heading[1])
        item = {
            "name": ru, "kind": {"methods": "m", "properties": "p", "events": "e"}[kind],
            "args": variants(sections) if kind == "methods" else [],
            "types": item_types(body.get("Возвращаемое значение", "") if kind == "methods" else body.get("Описание", "")),
            "where": text(body.get("Доступность", "")).split(".")[0].lower(),
            "old": "Не рекомендуется использовать" in head,
        }
        for alias in {ru.lower(), en.lower()} - {""}:
            types[owner]["members"][alias] = item
    for item in types.values():  # часть перечислений оформлена как типы со свойствами без типа значения
        values = item["members"].values()
        item["enum"] |= bool(values) and not item["ctors"] and all(m["kind"] == "p" and m["types"] is None for m in values)
    return types


if __name__ == "__main__":
    index = build(sys.argv[1])
    Path(sys.argv[2]).write_text(json.dumps(index, ensure_ascii=False), encoding="utf-8")
    print(f"Типов {len(index)}, членов {sum(len({id(m) for m in t['members'].values()}) for t in index.values())}")
