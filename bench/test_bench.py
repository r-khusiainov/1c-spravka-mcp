"""python -m unittest test_bench — без справки проверяется разбор кода; с index.json ещё и образцы решений."""
import json
import unittest
from pathlib import Path

from bsl import Checker
from run import codex_result, evaluate
from tasks import TASKS


def member(name, kind="m", args=(), types=None, where="", old=False):
    return {"name": name, "kind": kind, "args": [list(a) for a in args], "types": types, "where": where, "old": old}


def kind(name, members=(), ctors=(), element=None, enum=False):
    return {"name": name, "en": "", "enum": enum, "members": {m["name"].lower(): m for m in members}, "ctors": [list(c) for c in ctors], "element": element, "where": ""}


INDEX = {
    "objects/Global context": kind("ГлобальныйКонтекст", [member("Сообщить", args=[(1, 2, [0])]), member("Спросить", args=[(1, 1, [0])], where="тонкий клиент")]),
    "Таблица": kind("Таблица", [member("Найти", args=[(1, 2, [0])], types=["Строка"]), member("Копия", args=[(0, 0, [])], types=["Таблица"])], [(0, 0, [])], ["Строка"]),
    "Строка": kind("СтрокаТаблицы", [member("<Имя колонки>", "p"), member("Номер", args=[(0, 0, [])])]),
    "Ответ": kind("Ответ", [member("Да", "p")], enum=True),
}


class CheckerTest(unittest.TestCase):
    def issues(self, code, **options):
        return [kind for kind, _ in Checker(INDEX).check(code, {"Т": "Таблица"}, **options)[0]]

    def test_correct_code(self):
        code = """Процедура А(Т)
            К = Т.Копия(); // Т.НетТакого()
            Для Каждого С Из К Цикл
                С.Цена = С.Номер() + 1; Сообщить("Т.НетТакого() ""и"" ещё", );
            КонецЦикла;
            Если К.Найти(1, ) = Неопределено И Ответ.Да <> Ответ.Да Тогда Возврат; КонецЕсли;
            Б(К[0].Цена);
        КонецПроцедуры
        Процедура Б(Цена) КонецПроцедуры"""
        self.assertEqual([], self.issues(code))

    def test_errors(self):
        for code, expected in {
            "Т.Удалить();": "выдумано", "Т.Копия().Удалить();": "выдумано", "К = Новый Таблица; К.Имя = 1;": "выдумано",
            "Для Каждого С Из Т Цикл С.Удалить(); КонецЦикла;": "выдумано", "А = Новый НетТакого();": "выдумано", "НетТакого(1);": "выдумано",
            "А = Ответ.Может;": "выдумано", "Т.Найти();": "параметры", "Т.Найти(1, 2, 3);": "параметры", "Т.Найти(, 2);": "параметры",
            "Спросить(1);": "контекст", "ОбщегоНазначения.Сообщить(1);": "чужое",
        }.items():
            self.assertEqual([expected], self.issues(code), code)

    def test_directive_changes_context(self):
        self.assertEqual([], self.issues("&НаКлиенте\nПроцедура А() Спросить(1); КонецПроцедуры"))

    def test_unknown_type_is_not_an_error(self):
        self.assertEqual([], self.issues("Процедура А(Что) Что.Угодно(1, 2, 3); КонецПроцедуры"))


class CodexTest(unittest.TestCase):
    def events(self, *items):
        done = [{"type": "item.completed", "item": item} for item in (*items, {"type": "agent_message", "text": "ответ"})]
        return [*done, {"type": "turn.completed", "usage": {"input_tokens": 10, "cached_input_tokens": 4, "output_tokens": 2}}]

    def test_own_resource_list_is_not_foreign(self):
        own = {"type": "mcp_tool_call", "server": "codex", "tool": "list_mcp_resources", "status": "completed"}
        call = {"type": "mcp_tool_call", "server": "help", "tool": "info", "arguments": {"name": "А"}, "status": "completed"}
        result = codex_result(self.events(own, call), "")
        self.assertEqual((['info{"name": "А"}'], 10, 4, 2), (result["вызовы"], result["вход"], result["из кэша"], result["выход"]))

    def test_foreign_tools_are_rejected(self):
        for item in ({"type": "command_execution"}, {"type": "web_search"}, {"type": "mcp_tool_call", "server": "другой", "tool": "info"}):
            with self.assertRaises(RuntimeError):
                codex_result(self.events(item), "")


@unittest.skipUnless(Path("index.json").exists(), "нет index.json")
class SampleTest(unittest.TestCase):
    def test_samples_pass(self):
        checker = Checker(json.loads(Path("index.json").read_text(encoding="utf-8")))
        for task in TASKS:
            verdict = evaluate(checker, task, f"```bsl\n{task['образец']}\n```")
            self.assertTrue(verdict["решено"], f"{task['имя']}: {verdict}")

    def test_values_without_pages(self):
        code = "А = СпособSMTPАутентификации.Login;"
        self.assertEqual([], Checker(json.loads(Path("index.json").read_text(encoding="utf-8"))).check(code, {})[0])


if __name__ == "__main__":
    unittest.main()
