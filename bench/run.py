"""Замер: одни и те же задачи агент решает без справки и со справкой, скрипт проверяет код по эталону.

python run.py run --url http://127.0.0.1:8080/mcp [--agent codex] [--model sonnet] [--repeat 3] [--only http-post,email]
python run.py run --agent codex --jar mcp-bsl-context.jar --platform "C:\\Program Files\\1cv8\\8.3.27.1606"
python run.py report [--compare 1.0.3=results-1.0.3]
"""
import argparse
import json
import os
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


def server(options):
    """Подключение справки: по адресу или запуском JAR на этом компьютере."""
    if options.jar:
        return {"command": options.java, "args": ["-jar", str(Path(options.jar).resolve()), "--platform-path", options.platform]}
    return {"url": options.url}


def events_of(text):
    for line in text.splitlines():
        try:
            yield json.loads(line)
        except ValueError:
            continue


def claude_session(program, task, with_help, options):
    model, help_server = options.model or "sonnet", server(options)
    if "url" in help_server:
        help_server["type"] = "http"
    command = [program, "-p", "--model", model, "--output-format", "stream-json", "--verbose", "--no-session-persistence",
               "--setting-sources", "", "--strict-mcp-config", "--tools", ""]
    with tempfile.TemporaryDirectory() as folder:  # пустой каталог: без CLAUDE.md и файлов проекта
        if with_help:
            config = Path(folder, "mcp.json")
            config.write_text(json.dumps({"mcpServers": {"help": help_server}}), encoding="utf-8")
            command += ["--mcp-config", str(config), "--allowedTools", "mcp__help"]
        started = time.time()
        done = subprocess.run(command, input=prompt(task), capture_output=True, text=True, encoding="utf-8", cwd=folder, timeout=options.timeout)
    events = list(events_of(done.stdout))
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
        "из кэша": usage.get("cache_read_input_tokens", 0), "выход": usage.get("output_tokens", 0), "цена": result.get("total_cost_usd", 0),
    }


CODEX_CONFIG = """# Создан run.py. Замер не должен видеть ваши инструкции, навыки, подключения и командную строку
approval_policy = "never"
sandbox_mode = "read-only"
web_search = "disabled"
model_reasoning_effort = {effort}
project_doc_max_bytes = 0
[skills]
include_instructions = false
[features]
shell_tool = false
unified_exec = false
multi_agent = false
plugins = false
apps = false
hooks = false
goals = false
image_generation = false
view_image = false
sleep_tool = false
"""


CODEX_OWN = {"list_mcp_resources", "list_mcp_resource_templates", "read_mcp_resource"}


def codex_model(home):
    """Модель по умолчанию: Codex не сообщает её в событиях, но хранит список моделей по порядку предпочтения."""
    try:
        models = json.loads((home / "models_cache.json").read_text(encoding="utf-8"))["models"]
        return min((m for m in models if m.get("visibility") == "list"), key=lambda m: m["priority"])["slug"]
    except (OSError, ValueError, KeyError):
        return None


def codex_home(options):
    """Отдельная папка настроек Codex: вход выполняется в неё один раз, рабочие настройки не затрагиваются."""
    home = Path(options.codex_home).resolve()
    home.mkdir(parents=True, exist_ok=True)
    quoted = lambda value: json.dumps(value, ensure_ascii=False)  # строки и списки JSON допустимы и в TOML
    (home / "config.toml").write_text(CODEX_CONFIG.format(effort=quoted(options.effort)), encoding="utf-8")
    keys = "".join(f"{key} = {quoted(value)}\n" for key, value in server(options).items())
    (home / "spravka.config.toml").write_text(
        f"[mcp_servers.help]\n{keys}required = true\nstartup_timeout_sec = 120\ndefault_tools_approval_mode = \"approve\"\n", encoding="utf-8")
    return home


def codex_result(events, stderr):
    items = [e["item"] for e in events if e.get("type") == "item.completed"]
    messages = [item["text"] for item in items if item.get("type") == "agent_message"]
    finished = next((e for e in events if e.get("type") == "turn.completed"), None)
    if finished is None or not messages:
        reasons = [str(e.get("message") or e.get("error")) for e in events if e.get("type") in ("error", "turn.failed")]
        raise RuntimeError("; ".join(reasons)[-800:] or stderr.strip()[-800:] or "codex не вернул результат")
    foreign = {item.get("type") for item in items} & {"command_execution", "file_change", "web_search"}
    calls = [item for item in items if item.get("type") == "mcp_tool_call"]
    # Просмотр списка подключений встроен в сам Codex: без подключений он пуст и подсказкой не служит
    foreign |= {f"{item.get('server')}.{item.get('tool')}" for item in calls
                if item.get("server") != "help" and not (item.get("server") == "codex" and item.get("tool") in CODEX_OWN)}
    calls = [item for item in calls if item.get("server") == "help"]
    if foreign:
        raise RuntimeError(f"сеанс не чистый, агент пользовался посторонними средствами: {', '.join(sorted(foreign))}")
    if calls and all(item.get("status") == "failed" for item in calls):
        raise RuntimeError(f"обращения к справке не выполнены: {calls[0].get('error')}")
    usage = finished.get("usage", {})
    return {
        "ответ": messages[-1], "вызовы": [item["tool"] + json.dumps(item.get("arguments", {}), ensure_ascii=False) for item in calls],
        "вход": usage.get("input_tokens", 0), "из кэша": usage.get("cached_input_tokens", 0), "выход": usage.get("output_tokens", 0), "цена": None,
    }


def codex_session(program, task, with_help, options):
    command = [program, "exec", "--json", "--ephemeral", "--ignore-rules", "--skip-git-repo-check"]
    command += (["--model", options.model] if options.model else []) + (["--profile", "spravka"] if with_help else []) + ["-"]
    home = Path(options.codex_home).resolve()
    environment = {**os.environ, "CODEX_HOME": str(home)}
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as folder:
        started = time.time()
        done = subprocess.run(command, input=prompt(task), capture_output=True, text=True, encoding="utf-8", errors="replace", cwd=folder, env=environment, timeout=options.timeout)
    events = list(events_of(done.stdout))
    model = options.model or codex_model(home) or "модель по умолчанию"
    return {**codex_result(events, done.stderr), "модель": f"Codex, {model}, {options.effort}", "секунд": round(time.time() - started, 1)}


def run(options, checker):
    if options.jar and not options.platform:
        sys.exit("Вместе с --jar укажите --platform: каталог платформы 1С")
    program = shutil.which(options.program or options.agent) or sys.exit(f"Не найдена команда {options.program or options.agent}: установите её и выполните вход")
    session = {"claude": claude_session, "codex": codex_session}[options.agent]
    if options.agent == "codex":
        home = codex_home(options)
        status = subprocess.run([program, "login", "status"], capture_output=True, env={**os.environ, "CODEX_HOME": str(home)}, stdin=subprocess.DEVNULL)
        if status.returncode and not os.environ.get("CODEX_API_KEY"):
            sys.exit(f"Выполните вход для замера: задайте переменную CODEX_HOME={home} и запустите codex login")
    name = re.sub(r"[^\w.-]", "_", f"codex-{options.model or 'default'}-{options.effort}" if options.agent == "codex" else options.model or "sonnet")
    chosen = [t for t in TASKS if not options.only or t["имя"] in options.only.split(",")]
    todo = []
    for number in range(1, options.repeat + 1):
        for task in chosen:
            for mode in MODES:
                if options.mode and mode != options.mode:
                    continue
                path = Path(options.results, name, mode, f"{task['имя']}-{number}.json")
                if not path.exists():
                    todo.append((task, mode, path))
    random.shuffle(todo)  # чтобы время суток и нагрузка не достались одному режиму
    print(f"Сеансов: {len(todo)}, {name}, одновременно {options.jobs}")
    failures = []

    def work(item):
        task, mode, path = item
        if len(failures) >= 3:
            return
        try:
            data = session(program, task, MODES[mode], options)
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
        sources = {mode: folder / mode for mode in MODES}
        for item in options.compare:  # ещё один столбец «со справкой», например другая версия сервера
            title, _, other = item.partition("=")
            sources[f"со справкой, {title}"] = Path(other, folder.name, "со справкой")
        for mode, source in sources.items():
            for path in sorted(source.glob("*.json")):
                data = json.loads(path.read_text(encoding="utf-8"))
                name = path.stem.rsplit("-", 1)[0]
                if name in by_name:
                    rows.setdefault(mode, {})[path.stem] = (name, data, evaluate(checker, by_name[name], data["ответ"]))
        if len(rows) < len(sources):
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

        cached = {mode: [d["из кэша"] for _, d, _ in rows[mode] if "из кэша" in d] for mode in rows}  # в старых результатах этого нет
        measures = [
            (f"Сеансов без ошибок в API, из {total}", lambda m: count(m, lambda r: r[2]["без ошибок"])),
            ("Код не выдан", lambda m: count(m, lambda r: "```" not in r[1]["ответ"])),
            (f"Задача решена, из {total}", lambda m: count(m, lambda r: r[2]["решено"])),
            ("Выдуманных методов, свойств и типов", lambda m: issues(m, "выдумано")),
            ("Вызовов с неверным числом параметров", lambda m: issues(m, "параметры")),
            ("Вызовов, недоступных в этом контексте", lambda m: issues(m, "контекст")),
            ("Обращений к чужим модулям", lambda m: issues(m, "чужое")),
            ("Устаревших вызовов (ошибкой не считаются)", lambda m: issues(m, "устарело")),
            ("Обращений к справке, медиана", lambda m: middle(m, "вызовы")),
            ("Время, с, медиана", lambda m: middle(m, "секунд")),
            ("Входные токены, медиана", lambda m: int(middle(m, "вход"))),
            ("из них из кэша", lambda m: int(statistics.median(cached[m])) if cached[m] else "—"),
            ("Выходные токены, медиана", lambda m: int(middle(m, "выход"))),
            ("Цена по тарифу API, $, всего", lambda m: round(sum(d["цена"] or 0 for _, d, _ in rows[m]), 2) if any(d["цена"] for _, d, _ in rows[m]) else "—"),
        ]
        model = max((d["модель"] for r in rows.values() for _, d, _ in r), key=lambda name: "по умолчанию" not in name) if total else folder.name
        lines += [f"## {model}", "", "| | " + " | ".join(sources) + " |", "|---|" + "---:|" * len(sources)]
        lines += [f"| {title} | " + " | ".join(str(value(mode)) for mode in sources) + " |" for title, value in measures] if total else []
        everything = {mode: len(list(source.glob("*.json"))) for mode, source in sources.items()}
        lines += ["", "Сравниваются только сеансы, у которых задача и повтор есть во всех столбцах. Всего сеансов: " + ", ".join(f"{mode} — {n}" for mode, n in everything.items()) + "."]
        lines += ["", "Задачи, решено сеансов:", "", "| Задача | " + " | ".join(sources) + " |", "|---|" + "---:|" * len(sources)]
        for task in TASKS:
            if any(row[0] == task["имя"] for row in rows["без справки"]):
                cells = []
                for mode in sources:
                    own = [v for name, _, v in rows[mode] if name == task["имя"]]
                    cells.append(f"{sum(v['решено'] for v in own)} из {len(own)}")
                lines.append(f"| {task['имя']} | " + " | ".join(cells) + " |")
        for mode in sources:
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
    parser.add_argument("--jar", help="вместо адреса: JAR сервера, запускается на этом компьютере")
    parser.add_argument("--platform", help="каталог платформы 1С для --jar")
    parser.add_argument("--java", default="java")
    parser.add_argument("--agent", choices=["claude", "codex"], default="claude")
    parser.add_argument("--model", help="по умолчанию sonnet для claude и модель Codex по умолчанию")
    parser.add_argument("--effort", default="medium", help="глубина рассуждений, только для codex")
    parser.add_argument("--codex-home", default="codex-home", help="папка настроек Codex для замера")
    parser.add_argument("--repeat", type=int, default=3)
    parser.add_argument("--jobs", type=int, default=2)
    parser.add_argument("--only", help="имена задач через запятую")
    parser.add_argument("--mode", choices=list(MODES), help="только один режим")
    parser.add_argument("--compare", action="append", default=[], metavar="НАЗВАНИЕ=КАТАЛОГ", help="для report: добавить столбец «со справкой» из другого каталога результатов")
    parser.add_argument("--results", default="results")
    parser.add_argument("--timeout", type=int, default=600)
    parser.add_argument("--program", help="путь к claude или codex, если команды нет в PATH")
    options = parser.parse_args()
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    checker = Checker(json.loads(Path(options.index).read_text(encoding="utf-8")))
    (run if options.command == "run" else report)(options, checker)


if __name__ == "__main__":
    main()
