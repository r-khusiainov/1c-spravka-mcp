"""Сверка двух серверов справки: одинаковые запросы lookup по всем типам и членам.

python tools/compare.py http://127.0.0.1:8080/mcp http://127.0.0.1:8081/mcp

Имена берутся у первого сервера: список типов — поиском, члены — записью «Тип.*».
"""
import difflib
import json
import string
import sys
import urllib.request


def client(url):
    def call(tool, **arguments):
        body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": arguments}}).encode()
        headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
        with urllib.request.urlopen(urllib.request.Request(url, body, headers), timeout=120) as answer:
            text = answer.read().decode("utf-8")
        line = next(part for part in (part.removeprefix("data:").strip() for part in text.splitlines()) if part.startswith("{"))
        return json.loads(line)["result"]["content"][0]["text"]
    return call


def main():
    a, b = client(sys.argv[1]), client(sys.argv[2])
    letters = "абвгдежзийклмнопрстуфхцчшщэюя" + string.ascii_lowercase
    types = set()
    for x in letters:  # начало имени из двух букв: ответ search ограничен 50 строками
        for y in letters:
            for line in a("search", query=x + y, type="type", limit=50).splitlines():
                kind, _, rest = line.partition(" ")
                if kind in ("тип", "перечисление"):
                    types.add(rest.split(" — ")[0].split(" ⚠️")[0])
    print(f"Типов: {len(types)}")
    total, different = 0, []
    for name in sorted(types):
        for query in (name, f"Новый {name}", f"{name}.*"):
            total += 1
            left, right = a("lookup", names=[query]), b("lookup", names=[query])
            if left != right:
                different.append((query, left, right))
    print(f"Запросов: {total}, отличается: {len(different)}")
    for query, left, right in different[:20]:
        print(f"\n## {query}")
        print("\n".join(list(difflib.unified_diff(left.splitlines(), right.splitlines(), lineterm="", n=0))[2:12])[:1500])


if __name__ == "__main__":
    main()
