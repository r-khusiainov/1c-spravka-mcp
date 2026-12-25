package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestChain(t *testing.T) {
	block := func(total, size, next int, data string) string {
		return fmt.Sprintf("\r\n%08x %08x %08x \r\n", total, size, next) + data
	}
	first := block(7, 4, 35, "абв"[:4])
	data := []byte(first + block(0, 4, math.MaxInt32, "абв"[4:]+"!.")) // хвост блока в запись не входит
	size := func(at int) int {
		n, err := strconv.ParseInt(string(data[at:at+8]), 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		return int(n)
	}
	if len(first) != 35 {
		t.Fatal(len(first))
	}
	if got := chain(data, 0, size); !bytes.Equal(got, []byte("абв!")) {
		t.Errorf("%q", got)
	}
}

func TestPlainPage(t *testing.T) {
	title, text := plainPage("<html><head><style>p {}</style></head><body><h1>Функция А (B)</h1><p>Первая\r\nстрока &lt;Имя&gt;.</p><pre>ВЫБРАТЬ\r\n  1</pre>" +
		"<table><tr><td><p>Поле1</p></td><td>Поле2</td></tr></table><p>см. также: Ещё</p></body></html>")
	if title != "Функция А (B)" || text != "Первая строка <Имя>.\nВЫБРАТЬ\n1\nПоле1 | Поле2" {
		t.Errorf("%q %q", title, text)
	}
}

func TestTopicKey(t *testing.T) {
	for name, want := range map[string]string{"РАЗНОСТЬДАТ(Дата1, Дата2)": "разностьдат", "ИТОГИ … ПО": "итоги по", "ИТОГИ ... ПО": "итоги по", "#Если Сервер Тогда": "#если", "Для  Каждого": "для каждого", "?(А, Б, В)": "?"} {
		if got := topicKey(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestNoLanguageFiles(t *testing.T) {
	l := loadLanguage(t.TempDir())
	if l.find("РАЗНОСТЬДАТ") != nil || l.similar("РАЗНОСТЬДАТ") != nil || l.search("разность дат") != nil || l.joined("разность дат") != nil {
		t.Error("без файлов справки языка что-то нашлось")
	}
	broken := t.TempDir()
	_ = os.WriteFile(filepath.Join(broken, queryFile), []byte("не справка"), 0o644)
	if l = loadLanguage(broken); len(l.topics) > 0 {
		t.Error("повреждённый файл принят")
	}
}

// withFiles — настоящая справка, рядом с которой лежат shquery_ru.hbk и shlang_ru.hbk.
func withFiles(t *testing.T) *shelf {
	s := help(t)
	b, _ := s.book("")
	x, err := b.index()
	if err != nil {
		t.Fatal(err)
	}
	if x.language.find("РАЗНОСТЬДАТ") == nil || x.language.find("ВызватьИсключение") == nil {
		t.Skip("рядом с основной справкой нет " + queryFile + " или " + statementsFile)
	}
	return s
}

func TestLanguage(t *testing.T) {
	s := withFiles(t)
	for name, want := range map[string]string{
		"РАЗНОСТЬДАТ": "Язык запросов: Функция РАЗНОСТЬДАТ",
		"DATEDIFF":    "Язык запросов: Функция РАЗНОСТЬДАТ",
		"РАЗНОСТЬДАТ(Д1, Д2, ДЕНЬ)": "Язык запросов: Функция РАЗНОСТЬДАТ",
		"ЕСТЬNULL":              "ЕСТЬNULL = ISNULL",
		"АВТОНОМЕРЗАПИСИ":       "RECORDAUTONUMBER",
		"ВЫРАЗИТЬ":              "СТРОКА [(Длина)]",
		"ПОДОБНО":               "СПЕЦСИМВОЛ = ESCAPE",
		"ИНДЕКСИРОВАТЬ ПО":      "Предложение ИНДЕКСИРОВАТЬ ПО",
		"В ИЕРАРХИИ":            "принадлежности по иерархии",
		"ДЛЯ ИЗМЕНЕНИЯ":         "FOR UPDATE",
		"ЛЕВОЕ СОЕДИНЕНИЕ":      "Левое внешнее соединение",
		"ИТОГИ":                 "Расчет итогов запроса",
		"ВызватьИсключение":     "[ДополнительнаяИнформация]",
		"Raise":                 "Встроенный язык: ВызватьИсключение",
		"Ждать":                 "8.3.18",
		"КонецПопытки":          "Встроенный язык: Попытка",
		"ДобавитьОбработчик":    "AddHandler",
		"&ИзменениеИКонтроль":   "Встроенный язык: Аннотации",
		"НаСервереБезКонтекста": "Встроенный язык: Директивы компиляции",
		"#Если Сервер Тогда":    "Инструкции препроцессора",
		"Выполнить":             "метод Запрос.Выполнить()",
		"РАЗНОСТЬДАТА":          "язык запросов: Функция РАЗНОСТЬДАТ",
		"Запрос.Выполнить":      "Запрос.Выполнить() → РезультатЗапроса",
		"Новый Запрос":          "Новый Запрос(",
	} {
		if text, failed := call(t, s, "lookup", map[string]any{"names": []string{name}}); failed || !strings.Contains(text, want) {
			t.Errorf("%s: %s", name, first(text, 400))
		}
	}
	// Одно имя в коде и в запросе: сначала прежняя карточка, затем страница языка запросов
	for _, name := range []string{"СтрНайти", "Год", "Лев", "Tan", "Строка"} {
		text, _ := call(t, s, "lookup", map[string]any{"names": []string{name}})
		if !strings.HasPrefix(text, name+"(") || !strings.Contains(text, separator+queryLanguage+": ") {
			t.Errorf("%s: %s", name, first(text, 400))
		}
	}
	// Пример: у метода — только код, у функции запроса — страница целиком, примеры в её тексте
	if text, _ := call(t, s, "lookup", map[string]any{"names": []string{"СтрНайти", "РАЗНОСТЬДАТ"}, "find": "Пример"}); !strings.Contains(text, "Число\nПример:\nЕсли СтрНайти(") || !strings.Contains(text, "ВЫБРАТЬ РАЗНОСТЬДАТ(") || strings.Contains(text, "❌") {
		t.Error(text)
	}
	if text, _ := call(t, s, "lookup", map[string]any{"names": []string{"Попытка"}, "find": "невосстановимым"}); !strings.Contains(text, "невосстановимым") || length(text) > 1500 {
		t.Error(first(text, 300))
	}
}

func TestLanguageSearch(t *testing.T) {
	s := withFiles(t)
	for query, want := range map[string]string{
		"РАЗНОСТЬДАТ": "Язык запросов: Функция РАЗНОСТЬДАТ", "разность дат в запросе": "Функция РАЗНОСТЬДАТ", "вызвать исключение": "ВызватьИсключение (Raise)",
		"СтрНайти": "В справке по языку:\nязык запросов: Функция СтрНайти", "временная таблица в запросе": "Предложение ПОМЕСТИТЬ",
	} {
		if text, failed := call(t, s, "search", map[string]any{"query": query}); failed || !strings.Contains(text, want) {
			t.Errorf("%s: %s", query, first(text, 400))
		}
	}
	for _, query := range []string{"Массив", "ЗаписьТекста", "открыть форму"} {
		if text, _ := call(t, s, "search", map[string]any{"query": query}); strings.Contains(text, "В справке по языку") {
			t.Errorf("%s: лишние страницы языка", query)
		}
	}
}
