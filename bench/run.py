"""Замер: одни и те же задачи агент решает без справки и со справкой, скрипт проверяет код по эталону.

python run.py run --index index.json --url http://127.0.0.1:8080/mcp [--model sonnet] [--repeat 3] [--only http-post,email]
python run.py report --index index.json
"""
import argparse
import json
import random
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from bsl import Checker
from tasks import TASKS

MODES = {"без справки": False, "со справкой": True}
FAILS = ("выдумано", "параметры", "контекст", "чужое")
PROMPT = """Напиши код на встроенном языке 1С:Предприятие, платформа 8.3.27, режим совместимости не используется.

{text}

Где выполняется: {place}.
{params}Библиотеку стандартных подсистем и общие модули конфигурации не используй: только возможности платформы.
Ответ — одна процедура или функция целиком в блоке ```bsl, при необходимости с директивой компиляции. Код должен работать без правок."""


def prompt(task):
    place = {"сервер": "сервер", "клиент": "тонкий клиент"}[task["контекст"]] + (", модуль управляемой формы" if task["форма"] else ", общий модуль")
    params = "".join(f"- {name} ({kind})\n" for name, kind in task["параметры"].items())
    return PROMPT.format(text=task["текст"], place=place, params=f"Параметры:\n{params}" if params else "")


def evaluate(checker, task, answer):
    blocks = re.findall(r"```[^\n]*\n(.*?)```", answer, re.S)
    issues, used, unknown = checker.check("\n".join(blocks), task["параметры"], task["контекст"], task["форма"], task["есть"])
    missing = [" или ".join(group) for group in task["нужно"] if not any(name.lower() in used for name in group)]
    clean = bool(blocks) and not any(kind in FAILS for kind, _ in issues)
    return {"замечания": issues, "не использовано": missing, "без ошибок": clean, "решено": clean and not missing, "без типа": unknown}


def session(claude, task, with_help, url, model, timeout):
    command = [claude, "-p", "--model", model, "--output-format", "stream-json", "--verbose", "--no-session-persistence",
               "--setting-sources", "", "--strict-mcp-config", "--tools", ""]
    with tempfile.TemporaryDirectory() as folder:  # пустой каталог: без CLAUDE.md и файлов проекта
        if with_help:
            config = Path(folder, "mcp.json")
            config.write_text(json.dumps({"mcpServers": {"help": {"type": "http", "url": url}}}), encoding="utf-8")
            command += ["--mcp-config", str(config), "--allowedTools", "mcp__help"]
        started = time.time()
        done = subprocess.run(command, input=prompt(task), capture_output=True, text=True, encoding="utf-8", cwd=folder, timeout=timeout)
    events = []
    for line in done.stdout.splitlines():
        try:
            events.append(json.loads(line))
        except ValueError:
            continue
    init = next((e for e in events if e.get("type") == "system" and e.get("subtype") == "init"), {})
    result = next((e for e in events if e.get("type") == "result"), None)
    if result is None or result.get("is_error"):
        raise RuntimeError((result or {}).get("result") or done.stderr.strip()[-500:] or "claude не вернул результат")
    tools = [name for name in init.get("tools", []) if name.startswith("mcp__help")]
    if with_help and not tools:
        raise RuntimeError(f"сервер справки не подключился: {init.get('mcp_servers')}")
    calls = [block["name"].removeprefix("mcp__help__") + json.dumps(block.get("input", {}), ensure_ascii=False)
             for e in events if e.get("type") == "assistant" for block in e["message"].get("content", []) if block.get("type") == "tool_use"]
    usage = result.get("usage", {})
    return {
        "ответ": result.get("result", ""), "модель": init.get("model", model), "вызовы": calls, "секунд": round(time.time() - started, 1),
        "вход": sum(usage.get(k, 0) for k in ("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens")),
        "выход": usage.get("output_tokens", 0), "цена": result.get("total_cost_usd", 0),
    }


def run(options, checker):
    claude = shutil.which(options.claude) or sys.exit("Не найдена команда claude: установите Claude Code и войдите в него")
    chosen = [t for t in TASKS if not options.only or t["имя"] in options.only.split(",")]
    todo = []
    for number in range(1, options.repeat + 1):
        for task in chosen:
            for mode in MODES:
                path = Path(options.results, options.model, mode, f"{task['имя']}-{number}.json")
                if not path.exists():
                    todo.append((task, mode, path))
    random.shuffle(todo)  # чтобы время суток и нагрузка не достались одному режиму
    print(f"Сеансов: {len(todo)}, модель {options.model}, одновременно {options.jobs}")
    failures = []

    def work(item):
        task, mode, path = item
        if len(failures) >= 3:
            return
        try:
            data = session(claude, task, MODES[mode], options.url, options.model, options.timeout)
        except (RuntimeError, subprocess.TimeoutExpired) as error:
            failures.append(str(error))
            print(f"СБОЙ {mode} · {path.stem}: {error}", flush=True)
            return
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(data, ensure_ascii=False, indent=1), encoding="utf-8")
        verdict = evaluate(checker, task, data["ответ"])
        print(f"{'решено' if verdict['решено'] else 'ОШИБКИ' if not verdict['без ошибок'] else 'неполно'} {mode} · {path.stem} · вызовов {len(data['вызовы'])}, {data['секунд']} с", flush=True)

    with ThreadPoolExecutor(options.jobs) as pool:
        list(pool.map(work, todo))
    if failures:
        print(f"\nСбоев: {len(failures)}. Они не оценены; повторный запуск выполнит только недостающие сеансы.")


def report(options, checker):
    by_name, lines = {t["имя"]: t for t in TASKS}, []
    for folder in sorted(p for p in Path(options.results).glob("*") if p.is_dir()):
        rows = {}
        for mode in MODES:
            for path in sorted((folder / mode).glob("*.json")):
                data = json.loads(path.read_text(encoding="utf-8"))
                name = path.stem.rsplit("-", 1)[0]
                if name in by_name:
                    rows.setdefault(mode, {})[path.stem] = (name, data, evaluate(checker, by_name[name], data["ответ"]))
        if len(rows) < 2:
            continue
        # Сравниваются только сеансы, которые есть в обоих режимах
        common = set.intersection(*(set(r) for r in rows.values()))
        rows = {mode: [r[key] for key in sorted(common)] for mode, r in rows.items()}
        total = len(common)

        def count(mode, test):
            return sum(1 for row in rows[mode] if test(row))

        def issues(mode, kind):
            return sum(1 for _, _, v in rows[mode] for k, _ in v["замечания"] if k == kind)

        def middle(mode, field):
            return statistics.median(d[field] if field != "вызовы" else len(d[field]) for _, d, _ in rows[mode])

        measures = [
            (f"Сеансов без ошибок в API, из {total}", lambda m: count(m, lambda r: r[2]["без ошибок"])),
            (f"Задача решена, из {total}", lambda m: count(m, lambda r: r[2]["решено"])),
            ("Выдуманных методов, свойств и типов", lambda m: issues(m, "выдумано")),
            ("Вызовов с неверным числом параметров", lambda m: issues(m, "параметры")),
            ("Вызовов, недоступных в этом контексте", lambda m: issues(m, "контекст")),
            ("Обращений к чужим модулям", lambda m: issues(m, "чужое")),
            ("Устаревших вызовов (ошибкой не считаются)", lambda m: issues(m, "устарело")),
            ("Обращений к справке, медиана", lambda m: middle(m, "вызовы")),
            ("Время, с, медиана", lambda m: middle(m, "секунд")),
            ("Входные токены, медиана", lambda m: int(middle(m, "вход"))),
            ("Выходные токены, медиана", lambda m: int(middle(m, "выход"))),
            ("Цена по тарифу API, $, всего", lambda m: round(sum(d["цена"] or 0 for _, d, _ in rows[m]), 2)),
        ]
        model = rows["без справки"][0][1]["модель"] if total else folder.name
        lines += [f"## {model}", "", "| | " + " | ".join(MODES) + " |", "|---|" + "---:|" * len(MODES)]
        lines += [f"| {title} | " + " | ".join(str(value(mode)) for mode in MODES) + " |" for title, value in measures] if total else []
        lines += ["", "Задачи, решено сеансов:", "", "| Задача | " + " | ".join(MODES) + " |", "|---|" + "---:|" * len(MODES)]
        for task in TASKS:
            if any(row[0] == task["имя"] for row in rows["без справки"]):
                cells = []
                for mode in MODES:
                    own = [v for name, _, v in rows[mode] if name == task["имя"]]
                    cells.append(f"{sum(v['решено'] for v in own)} из {len(own)}")
                lines.append(f"| {task['имя']} | " + " | ".join(cells) + " |")
        for mode in MODES:
            found = {}
            for name, _, verdict in rows[mode]:
                for kind, message in verdict["замечания"]:
                    found[(name, kind, message)] = found.get((name, kind, message), 0) + 1
                for message in verdict["не использовано"]:
                    found[(name, "не использовано", message)] = found.get((name, "не использовано", message), 0) + 1
            lines += ["", f"### Замечания: {mode}", ""] + [f"- {name} · {kind}: {message}" + (f" (×{n})" if n > 1 else "") for (name, kind, message), n in sorted(found.items())]
        lines.append("")
    text = "\n".join(lines) or "Нет задач, выполненных в обоих режимах"
    Path(options.results).mkdir(exist_ok=True)
    Path(options.results, "report.md").write_text(text, encoding="utf-8")
    print(text)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("command", choices=["run", "report"])
    parser.add_argument("--index", default="index.json", help="эталон из helpindex.py")
    parser.add_argument("--url", default="http://127.0.0.1:8080/mcp", help="адрес сервера 1c-spravka-mcp в режиме http")
    parser.add_argument("--model", default="sonnet")
    parser.add_argument("--repeat", type=int, default=3)
    parser.add_argument("--jobs", type=int, default=2)
    parser.add_argument("--only", help="имена задач через запятую")
    parser.add_argument("--results", default="results")
    parser.add_argument("--timeout", type=int, default=600)
    parser.add_argument("--claude", default="claude")
    options = parser.parse_args()
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    checker = Checker(json.loads(Path(options.index).read_text(encoding="utf-8")))
    (run if options.command == "run" else report)(options, checker)


if __name__ == "__main__":
    main()
