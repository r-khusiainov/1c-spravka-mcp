"""Проверка кода на встроенном языке по эталону: существуют ли методы, верно ли число параметров, доступны ли они в контексте.

Это не компилятор. Тип переменной выводится из условия задачи, конструктора и результата методов; где вывести нельзя, проверка молчит.
"""
import re

TOKEN = re.compile(
    r"""(?P<space>\s+|//[^\n]*|\#[^\n]*)|(?P<string>"(?:[^"]|"")*")|(?P<date>'[^']*')|(?P<number>\d+(?:\.\d+)?)"""
    r"""|(?P<directive>&\w+)|(?P<name>[^\W\d]\w*)|(?P<op><>|<=|>=|.)""", re.S)
KEYWORDS = set("""если тогда иначеесли иначе конецесли для каждого из по цикл конеццикла пока попытка исключение конецпопытки вызватьисключение
возврат продолжить прервать процедура функция конецпроцедуры конецфункции перем экспорт и или не истина ложь неопределено null новый выполнить
перейти асинх ждать знач добавитьобработчик удалитьобработчик""".split())
LITERALS = {"истина": ["=Булево"], "ложь": ["=Булево"], "неопределено": None, "null": None}
GLOBAL = "objects/Global context"
# Свойства конкретного вида элемента описаны в отдельных типах-расширениях
EXTENSIONS = {
    "ПолеФормы": "Расширение поля формы", "ГруппаФормы": "Расширение группы формы", "ТаблицаФормы": "Расширение таблицы формы",
    "ДекорацияФормы": "Расширение декорации формы", "ФормаКлиентскогоПриложения": "Расширение формы клиентского приложения",
}
SIMPLE = ("Строка", "Число", "Дата", "Булево")
FREE = ("COMОбъект",)  # состав членов справка не описывает
ENDLESS = ("Структура", "ФиксированнаяСтруктура")  # «Ключи, Значение1, Значение2…»: справка показывает одно значение


class Checker:
    def __init__(self, index):
        self.index = index
        for item in index.values():
            if item["name"] in FREE:
                item["free"] = True
            if item["name"] in ENDLESS:
                item["ctors"] = [[low, -1, required] for low, _, required in item["ctors"]]
        self.by_name = {}
        self.extra = {
            key: [other for other, extension in index.items() if extension["name"].startswith(EXTENSIONS[item["name"]] + " для") and "." not in extension["name"]]
            for key, item in index.items() if item["name"] in EXTENSIONS
        }
        for key, item in index.items():
            for name in {item["name"], item["en"]} - {""}:
                for alias in {name, name.split(".<")[0], re.sub(r" \(.*\)$", "", name)}:
                    self.by_name.setdefault(alias.lower(), []).append(key)

    def type(self, name):
        return self.by_name.get(name.lower())

    def check(self, code, variables=None, context="сервер", form=False, existing=()):
        """Замечания [(вид, текст)] и использованные члены {«Тип.Член»}; виды: выдумано, параметры, контекст, чужое, устарело."""
        return Run(self, code, variables or {}, context, form, existing).run()


class Run:
    def __init__(self, checker, code, variables, context, form, existing):
        self.c, self.index = checker, checker.index
        self.tokens = [(m.lastgroup, m[0]) for m in TOKEN.finditer(code) if m.lastgroup != "space"]
        self.i, self.context = 0, context
        self.issues, self.used, self.unknown = [], set(), 0
        self.given = {}
        for name, kinds in variables.items():
            keys = ["=" + kinds] if kinds in SIMPLE else [key for kind in kinds.split("|") for key in (checker.type(kind.strip()) or [])]
            if not keys:
                raise ValueError(f"В условии задачи неизвестный тип «{kinds}»")
            self.given[name.lower()] = keys
        self.vars = dict(self.given)
        self.form = checker.type("ФормаКлиентскогоПриложения") if form else []
        self.own = {self.tokens[i + 1][1].lower() for i, t in enumerate(self.tokens[:-1]) if t[1].lower() in ("процедура", "функция")}
        self.own |= {name.lower() for name in existing}
        if form:
            self.vars["этотобъект"] = self.vars["этаформа"] = self.given["этотобъект"] = self.given["этаформа"] = self.form

    # --- чтение
    def peek(self, shift=0):
        return self.tokens[self.i + shift] if self.i + shift < len(self.tokens) else ("end", "")

    def next(self):
        token = self.peek()
        self.i += 1
        return token

    def is_(self, *values):
        return self.peek()[0] != "string" and self.peek()[1].lower() in values

    def issue(self, kind, message):
        if (kind, message) not in self.issues:
            self.issues.append((kind, message))

    # --- операторы
    def run(self):
        while self.i < len(self.tokens):
            before = self.i
            self.statement()
            if self.i == before:
                self.i += 1
        return self.issues, self.used, self.unknown

    def statement(self):
        kind, value = self.peek()
        word = value.lower()
        if kind == "directive":
            self.context = "клиент" if word == "&наклиенте" else "сервер"
            self.next()
        elif word in ("процедура", "функция") and kind == "name":
            self.next(), self.next()
            self.vars = dict(self.given)
            self.parameters()
        elif word == "для" and kind == "name":
            self.loop()
        elif word == "перем" and kind == "name":
            self.next()
            while self.peek()[1] not in (";", ""):
                self.vars.setdefault(self.next()[1].lower(), None)
        elif kind == "name" and word not in KEYWORDS and self.peek(1)[1] == "=":
            self.next(), self.next()
            self.vars[word] = self.expression()
        elif kind in ("name", "string", "number", "date") or value in ("(", "?"):
            if word in KEYWORDS and word not in ("новый", "ждать", "не") and word not in LITERALS:
                self.next()
            else:
                self.expression()  # «Объект.Свойство = Значение» читается как сравнение: для проверки это одно и то же
        else:
            self.next()

    def parameters(self):
        if self.peek()[1] != "(":
            return
        self.next()
        while self.peek()[1] not in (")", ""):
            kind, value = self.next()
            if kind == "name" and value.lower() not in KEYWORDS:
                self.vars[value.lower()] = self.given.get(value.lower())
        self.next()
        if self.is_("экспорт"):
            self.next()

    def loop(self):
        self.next()
        if not self.is_("каждого"):
            name = self.next()[1].lower()
            self.vars[name] = ["=Число"]
            self.next()
            self.expression()
            return
        self.next()
        name = self.next()[1].lower()
        self.next()  # Из
        self.vars[name] = self.elements(self.expression())

    # --- выражения
    def expression(self):
        """Тип выражения, если это одна цепочка; у выражения с операциями — None."""
        result = self.term()
        single = True
        while self.peek()[1] in ("+", "-", "*", "/", "%", "=", "<>", "<", ">", "<=", ">=") or self.is_("и", "или"):
            self.next()
            self.term()
            single = False
        return result if single else None

    def term(self):
        while self.peek()[1] in ("-", "+") or self.is_("не"):
            self.next()
        if self.is_("ждать"):
            self.next()
            self.term()
            return None  # результат обещания в справке описан словами
        kind, value = self.peek()
        word = value.lower()
        if kind == "string":
            while self.peek()[0] == "string":
                self.next()
            return ["=Строка"]
        if kind in ("number", "date"):
            self.next()
            return ["=Число" if kind == "number" else "=Дата"]
        if value == "(":
            self.next()
            result = self.expression()
            self.expect(")")
            return self.chain(result, "")
        if value == "?":
            self.next()
            self.arguments()
            return self.chain(None, "")
        if word == "новый":
            self.next()
            return self.chain(self.constructor(), "")
        if kind == "name" and word in LITERALS:
            self.next()
            return LITERALS[word]
        if kind == "name" and word not in KEYWORDS:
            self.next()
            return self.chain(self.base(value), value)
        return None

    def expect(self, value):
        if self.peek()[1] == value:
            self.next()

    def arguments(self):
        """Читает «(а, , б)»; возвращает список: задан ли каждый параметр."""
        self.next()
        given, present = [], False
        while self.peek()[1] not in (")", ""):
            before = self.i
            if self.peek()[1] == ",":
                self.next()
                given.append(present)
                present = False
                if self.peek()[1] == ")":
                    given.append(False)
                    self.next()
                    return given
                continue
            self.expression()
            present = True
            if self.i == before:
                self.next()
        if present:
            given.append(True)
        self.expect(")")
        return given

    def constructor(self):
        if self.peek()[1] == "(":  # Новый("ИмяТипа", Параметры)
            self.arguments()
            return None
        name = self.next()[1]
        keys = self.c.type(name)
        given = self.arguments() if self.peek()[1] == "(" else []
        if not keys:
            self.issue("выдумано", f"Новый {name}: такого типа нет")
            return None
        forms = [form for key in keys for form in self.index[key]["ctors"]]
        self.count(f"Новый {name}", forms, given)  # если конструктора в справке нет, проверка молчит
        self.used.add(f"новый {self.index[keys[0]]['name'].lower()}")
        self.available(f"Новый {name}", [self.index[key]["where"] for key in keys])
        return keys

    def base(self, name):
        """Начало цепочки: переменная, глобальный метод или свойство, перечисление."""
        word, call = name.lower(), self.peek()[1] == "("
        if not call and word in self.vars:
            return self.vars[word]
        if call and word in self.own:
            self.arguments()
            return None
        for owner in [GLOBAL, *self.form]:
            item = self.index[owner]["members"].get(word)
            if item and (item["kind"] == "m") == call:
                return self.use(owner, item, name)
        if call:
            self.arguments()
            self.issue("выдумано", f"{name}(): такого метода нет")
            return None
        keys = [key for key in self.c.type(name) or [] if self.index[key]["enum"]]
        if keys:
            return keys
        if self.peek()[1] == "." and word not in ("этотобъект", "этаформа", "объект", "параметры", "элементы"):
            self.issue("чужое", f"{name}: нет в условии задачи и в платформе")
        return None

    def chain(self, keys, path):
        while True:
            mark = self.peek()[1]
            if mark == "[":
                self.next()
                self.expression()
                self.expect("]")
                keys, path = self.elements(keys), path + "[]"
            elif mark == "." and self.peek(1)[0] == "name":
                self.next()
                name = self.next()[1]
                path = f"{path}.{name}"
                keys = self.member(keys, name, path)
            else:
                return keys

    def member(self, keys, name, path):
        call = self.peek()[1] == "("
        known = None if keys is None else [key for key in keys if key != "=Неопределено" and not key.startswith("[]")]
        if not known or any(key not in self.index or self.index[key].get("free") for key in known if not key.startswith("=")):
            self.unknown += 1
            if call:
                self.arguments()
            return None
        found, dynamic = [], False
        for key in known + [extra for key in known for extra in self.c.extra.get(key, [])]:
            if key.startswith("="):
                continue
            members = self.index[key]["members"]
            item = members.get(name.lower())
            if item and (item["kind"] == "m") == call:
                found.append((key, item))
            dynamic |= not call and any(alias.startswith("<") for alias in members)
        if found:
            results = [self.use(key, item, path, read=index == 0, items=[item for _, item in found]) for index, (key, item) in enumerate(found)]
            return None if any(result is None for result in results) else [key for result in results for key in result]
        if call:
            self.arguments()
        if not dynamic:
            owner = " / ".join(sorted({key[1:] if key.startswith("=") else self.index[key]["name"] for key in known}))
            self.issue("выдумано", f"{path}{'()' if call else ''}: у «{owner}» такого {'метода' if call else 'свойства'} нет")
        return None

    def use(self, key, item, path, read=True, items=None):
        owner = self.index[key]["name"].split(".<")[0]
        self.used.add((item["name"] if key == GLOBAL else f"{owner}.{item['name']}").lower())
        if read:
            items = items or [item]
            if item["kind"] == "m":
                self.count(path, [form for other in items for form in other["args"]], self.arguments())
            self.available(path, [other["where"] for other in items])
            if all(other["old"] for other in items):
                self.issue("устарело", f"{path}: не рекомендуется использовать")
        if self.index[key]["enum"]:
            return [key]
        return item["types"]

    def count(self, path, forms, given):
        if not forms:
            return
        for low, high, required in forms:
            if len(given) >= low and (high < 0 or len(given) <= high) and all(i < len(given) and given[i] for i in required):
                return
        expected = " или ".join(sorted({f"{low}–{'…' if high < 0 else high}" if low != high else str(low) for low, high, _ in forms}))
        self.issue("параметры", f"{path}: передано {sum(given)} из {len(given)}, в справке {expected}")

    def available(self, path, places):
        words = {"клиент": "тонкий клиент", "сервер": "сервер"}[self.context]
        listed = [[part.strip() for part in place.split(",")] for place in places if place]
        if listed and not any(words in place for place in listed):
            self.issue("контекст", f"{path}: недоступно ({'тонкий клиент' if self.context == 'клиент' else 'сервер'})")

    def elements(self, keys):
        inner = [key[2:] for key in keys or [] if key.startswith("[]")]
        if inner:
            return inner
        if not keys or any(key.startswith("=") for key in keys):
            return None
        found = [self.index[key]["element"] for key in keys if key in self.index]
        return None if not found or any(item is None for item in found) else [key for item in found for key in item]
