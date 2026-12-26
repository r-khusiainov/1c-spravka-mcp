package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const methodPage = `<html><head><meta charset="utf-8"></head><body>
<h1 class="V8SH_pagetitle">Тип.Найти (Type.Find)</h1><p class="V8SH_title">Тип (Type)</p><p class="V8SH_heading">Найти (Find)</p>
<div class="__DEPRECATED_SHOW_STYLE__"><p class="not_used">Не рекомендуется использовать, начиная с версии 8.3.21.</p><ul><li>НайтиАсинх</li></ul></div>
<p class="V8SH_chapter">Синтаксис:</p>Найти(&lt;Что&gt;, &lt;Где&gt;)
<p class="V8SH_chapter">Параметры:</p><div class="V8SH_rubric">&lt;Что&gt; (обязательный)</div>Тип: <a href="v8help://a">Строка</a>, <a href="v8help://b">Число</a>.<br>Что искать.
<div class="V8SH_rubric">&lt;Где&gt; (необязательный)</div>Тип: Число. <br>Откуда:<ul><li>с начала <b>строки</b>;<li>с конца.</ul>
<p class="V8SH_chapter">Возвращаемое значение:</p>Тип: <a href="v8help://b">Число</a>.
<p class="V8SH_chapter">Описание:</p>Ищет значение в <Имя коллекции>.</p>
<HR><p class="V8SH_chapter">Доступность:</p>Сервер.</body></html>`

func TestMethodPage(t *testing.T) {
	p, err := parsePage(kindMethod, methodPage)
	if err != nil {
		t.Fatal(err)
	}
	if p.ru != "Найти" || p.en != "Find" || p.status.replacements[0] != "НайтиАсинх" || p.status.availability != "Сервер." || p.valueType != "Число" {
		t.Errorf("%+v", p)
	}
	if p.description != "Ищет значение в <Имя коллекции>." {
		t.Errorf("описание: %q", p.description)
	}
	a, b := p.signatures[0].parameters[0], p.signatures[0].parameters[1]
	if a.name != "Что" || a.typ != "Строка,Число" || !a.required || a.description != "Что искать." {
		t.Errorf("%+v", a)
	}
	if b.required || b.description != "Откуда:\n* с начала **строки**;\n* с конца." {
		t.Errorf("%+v", b)
	}
}

func TestExamplePage(t *testing.T) {
	page, err := parsePage(kindMethod, `<p class="V8SH_heading">Метод (Method)</p><p class="V8SH_chapter">Пример:</p><table><tr><td> <font>Если</font>&nbsp;А&nbsp;&gt;&nbsp;0&nbsp;<font>Тогда<BR></font>&nbsp;&nbsp;Б<font>(</font>);<br></td></tr></table><hr><p>Методическая информация</p>`)
	if err != nil || page.example != "Если А > 0 Тогда\n  Б();" {
		t.Errorf("%q %v", page.example, err)
	}
}

// Испорченный файл справки — ошибка, а не зависание.
func TestEmptyBlockInChain(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("ожидалась ошибка")
		}
	}()
	chain(make([]byte, 100), 0, func(at int) int {
		if at == 2 { // размер всей записи; у самого блока и размер, и следующий адрес — 0
			return 50
		}
		return 0
	})
}

// FuzzPage: разбор любой страницы заканчивается без паники.
func FuzzPage(f *testing.F) {
	f.Add("<")
	f.Add(`<p class="V8SH_heading">Метод (Method)</p><p class="V8SH_chapter">Параметры:</p><div class="V8SH_rubric"><p>&lt;А&gt; (необязательный)</p></div>Тип: <a href="v8help://1">Число</a>. <br><p class="V8SH_chapter">Пример:</p><table><tr><td>А</td></tr></table>`)
	f.Fuzz(func(_ *testing.T, source string) {
		for kind := kindMethod; kind <= kindMethod+5; kind++ {
			_, _ = parsePage(kind, source)
		}
	})
}

func TestUnknownChapterIsAnError(t *testing.T) {
	if _, err := parsePage(kindMethod, `<p class="V8SH_heading">А</p><p class="V8SH_chapter">Новый раздел:</p>`); err == nil {
		t.Error("неизвестный раздел не замечен")
	}
}

func TestNameWords(t *testing.T) {
	for _, pair := range [][2]string{{"ПолнотекстовыйПоискСписок", "СписокПолнотекстовогоПоиска"}, {"ПодсказкаПриВводе", "ПодсказкаВвода"}} {
		if similarity(nameWords(pair[0]), nameWords(pair[1])) != 1 {
			t.Error(pair)
		}
	}
	if s := similarity(nameWords("ПолучитьТелоКакСтроку"), nameWords("ПолучитьТелоКакПоток")); s == 1 {
		t.Error("разные имена признаны одинаковыми")
	}
	if d := distance([]rune("заминить"), []rune("заменить"), 2); d != 1 {
		t.Error(d)
	}
}

func TestVersions(t *testing.T) {
	root := t.TempDir()
	for _, v := range []string{"8.3.9.2170/bin", "8.3.27.1606/bin", "8.3.27.2130/bin", "8.3.24.1", "common"} {
		dir := filepath.Join(root, v)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if v != "common" {
			_ = os.WriteFile(filepath.Join(dir, helpFile), nil, 0o644)
		}
	}
	s, err := newShelf(root)
	if err != nil {
		t.Fatal(err)
	}
	for ask, want := range map[string]string{"": "8.3.27.2130", "8.3.27": "8.3.27.2130", "8.3.27.1606": "8.3.27.1606", "8.3.24": "8.3.24.1", "8.3.9": "8.3.9.2170"} {
		if b, err := s.book(ask); err != nil || b.version != want {
			t.Errorf("%q: %v %v", ask, b, err)
		}
	}
	if _, err := s.book("8.3.2"); err == nil {
		t.Error("8.3.2 не должна подходить к 8.3.27")
	}
	if !newer("", "8.3.27.1606") || newer("8.3.27.1606", "") || newer("", "") {
		t.Error("файл без версии должен быть основным")
	}
	if _, err := newShelf(filepath.Join(root, "common")); err == nil {
		t.Error("каталог без справки принят")
	}
	b, _ := s.book("")
	if _, err := b.index(); err == nil {
		t.Error("пустой файл справки принят")
	}
}

// help — настоящая справка: PLATFORM_PATH=/opt/1cv8/x86_64/8.3.27.1606 go test
func help(t *testing.T) *shelf {
	path := os.Getenv("PLATFORM_PATH")
	if path == "" {
		t.Skip("не задана PLATFORM_PATH")
	}
	if shared == nil {
		s, err := newShelf(path)
		if err != nil {
			t.Fatal(err)
		}
		shared = s
	}
	return shared
}

var shared *shelf

func post(t *testing.T, h http.Handler, path, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func call(t *testing.T, s *shelf, tool string, arguments any) (string, bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments}})
	var answer struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
		Error *rpcError
	}
	w := post(t, s, "/mcp", string(body))
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || answer.Error != nil {
		t.Fatalf("%v %s", err, w.Body)
	}
	return answer.Result.Content[0].Text, answer.Result.IsError
}

func TestLookup(t *testing.T) {
	s := help(t)
	for name, want := range map[string]string{
		"ТаблицаЗначений.Сортировать()": "ТаблицаЗначений.Сортировать(Колонки",
		"Новый HTTPЗапрос":              "Новый HTTPЗапрос(АдресРесурса",
		"СтрНайти":                      "СтрНайти(Строка",
		"StrFind":                       "СтрНайти(Строка",
		"Новый Массив":                  "Новый Массив(КоличествоЭлементов1, …, КоличествоЭлементовN?)",
		"Новый COMSafeArray":            "разм0, …, размN-1",
		"Макс":                          "Значение1, …, ЗначениеN",
		"ХешФункция":                    "SHA256",
		"Справочники.Номенклатура.НайтиПоКоду":             "СправочникМенеджер.<Имя справочника>.НайтиПоКоду(",
		"Справочники.Номенклатура":                         "Тип СправочникМенеджер.<Имя справочника>",
		"Справочник.Номенклатура":                          "Уточните тип",
		"СправочникСсылка.Пустая":                          "СправочникСсылка.<Имя справочника>.Пустая() → Булево",
		"ДокументОбъект.Записать":                          "ДокументОбъект.<Имя документа>.Записать(РежимЗаписи?",
		"СправочникСсылка.Номенклатура":                    "Тип СправочникСсылка.<Имя справочника>",
		"Catalogs.Items.FindByCode":                        ".НайтиПоКоду(",
		"ДокументТабличнаяЧасть.Количество":                "Табличная часть.Количество() → Число",
		"ТаблицаФормы.*Строк*":                             "ВыделенныеСтроки",
		"ГлобальныйКонтекст.ПриНачалеРаботыСистемы":        "Событие ГлобальныйКонтекст (Модуль приложения)",
		"ФоновыеЗаданияМенеджер.Выполнить":                 "МенеджерФоновыхЗаданий.Выполнить(ИмяМетода",
		"ПолнотекстовыйПоискСписок":                        "Тип СписокПолнотекстовогоПоиска",
		"ПолеФормы.ПодсказкаВвода":                         "описано здесь:\nРасширение поля формы для поля ввода.ПодсказкаВвода",
		"ПолеФормы.ПодсказкаПриВводе":                      "похожее:\nРасширение поля формы для поля ввода.ПодсказкаВвода",
		"ДокументDOM.СоздатьРазыменовательПространствИмен": "СоздатьРазыменовательПИ",
		"УправляемаяФорма.ИзменитьРеквизиты":               "ФормаКлиентскогоПриложения.ИзменитьРеквизиты(",
		"ЗаписьZipФайла":                                   "прежний элемент: мобильный клиент, мобильное приложение (клиент), мобильное приложение (сервер), мобильный автономный сервер):\nТип ЗаписьФайлаАрхива",
		"ЗаписьZipФайла.Добавить":                          "Замена:\nЗаписьФайлаАрхива.Добавить(",
		"ПодробноеПредставлениеОшибки":                     "веб-клиент):\nМенеджерОбработкиОшибок.ПодробноеПредставлениеОшибки(",
		"СпособSMTPАутентификации":                         "Login",
		"ОбъединитьПути":                                   "❌",
	} {
		if text, failed := call(t, s, "lookup", map[string]any{"names": []string{name}}); failed || !strings.Contains(text, want) {
			t.Errorf("%s: %s", name, first(text, 400))
		}
	}
	text, _ := call(t, s, "lookup", map[string]any{"names": []string{"Массив.Добавить", "МАССИВ.ДОБАВИТЬ", "СтрРазделить"}})
	if strings.Count(text, separator) != 1 {
		t.Error("повтор не убран")
	}
	if text, _ = call(t, s, "lookup", map[string]any{"names": "СтрНайти"}); !strings.HasPrefix(text, "СтрНайти(") {
		t.Error("одно имя строкой не принято")
	}
	if text, _ = call(t, s, "lookup", map[string]any{"names": []string{"ВыгрузитьЖурналРегистрации"}, "find": "сеанс"}); !strings.Contains(text, "* Сеанс (Session)") {
		t.Error(first(text, 300))
	}
}

// Пример приходит только по запросу; в карточке — пометка, что он есть.
func TestExample(t *testing.T) {
	s := help(t)
	for name, want := range map[string]string{
		"СтрНайти":                   "→ Число\nПример:\nЕсли СтрНайти(Сотрудник.Имя, \"Сергей\") > 0 Тогда\n    Сообщить(",
		"Новый Структура":            "Новый Структура(Ключи?, Значения?)\nПример:\nОтбор = Новый Структура(",
		"ТаблицаЗначений":            "Тип ТаблицаЗначений\nПример:\n",
		"ПоказатьИнформациюОбОшибке": "⚠️ Не рекомендуется",
	} {
		card, _ := call(t, s, "lookup", map[string]any{"names": []string{name}})
		if !strings.Contains(card, exampleMark) || strings.Contains(card, "\nПример:\n") {
			t.Errorf("%s: %s", name, card)
		}
		if text, _ := call(t, s, "lookup", map[string]any{"names": []string{name}, "find": "пример"}); !strings.Contains(text, want) || !strings.Contains(text, "\nПример:\n") {
			t.Errorf("%s: %s", name, text)
		}
	}
	if card, _ := call(t, s, "lookup", map[string]any{"names": []string{"ХешФункция"}}); strings.Contains(card, exampleMark) {
		t.Error("пометка без примера")
	}
}

// Член каждого типа находится и по полному имени, и по короткому: «СправочникСсылка.Пустая» — метод, а не справочник «Пустая».
func TestEveryMember(t *testing.T) {
	b, _ := help(t).book("")
	x, err := b.index()
	if err != nil {
		t.Fatal(err)
	}
	count, wrong := 0, 0
	for _, owner := range x.types {
		short, _, family := strings.Cut(owner.name, ".<")
		names := []string{owner.name}
		if family && len(x.names.candidates(short)) == 1 {
			names = append(names, short)
		}
		for _, name := range names {
			for _, m := range owner.members() {
				// Одноимённые события разных модулей и записи вида «F1...F12» по имени не различить
				if memberOf(owner, m.name) != m || strings.Contains(m.name, "...") {
					continue
				}
				card := x.lookup([]string{name + "." + m.name}, "")
				want := m.name
				if m.owner != "" {
					want = m.owner + "." + want
				}
				if m.kind == anEvent {
					want = "Событие " + want
				}
				count++
				if !strings.HasPrefix(card, want) {
					if wrong++; wrong < 10 {
						t.Errorf("%s.%s: %s", name, m.name, first(card, 200))
					}
				}
			}
		}
	}
	t.Logf("проверено имён: %d, неверных: %d", count, wrong)
}

func TestSearch(t *testing.T) {
	s := help(t)
	for query, want := range map[string]string{
		"СтрЗаминить": "СтрЗаменить(", "Запрос.Выполнить": "Запрос.Выполнить(", "StrReplace": "СтрЗаменить(", "заменить подстроку в строке": "СтрЗаменить(",
		"ValueTable Sort": "ТаблицаЗначений.Сортировать(", "ДокументОбъект.Записать": "ДокументОбъект.<Имя документа>.Записать(", "HS256": "АлгоритмПодписиТокенаДоступа.HS256", "jwt": "ТокенДоступа",
		"ФоновыеЗадания.Выполнить": "МенеджерФоновыхЗаданий.Выполнить(", "#ТонкийКлиент": "Инструкции препроцессора", "ПриНачалеРаботыСистемы": "Модуль приложения",
	} {
		text, failed := call(t, s, "search", map[string]any{"query": query})
		lines := strings.Split(text, "\n")
		if failed || !strings.Contains(strings.Join(lines[:min(len(lines), 5)], "\n"), want) {
			t.Errorf("%s: %s", query, first(text, 400))
		}
	}
}

func TestWrongCalls(t *testing.T) {
	s := help(t)
	for _, c := range []struct {
		tool, arguments, want string
	}{
		{"lookup", `{}`, "не указан обязательный параметр names"}, {"lookup", `{"names":[" "]}`, "names — список имён"}, {"lookup", `{"names":5}`, "параметр names"},
		{"search", `{}`, "не указан обязательный параметр query"}, {"search", `{"query":"Массив","limit":0}`, "limit — от 1 до 50"},
		{"search", `{"query":"Массив","type":"абв"}`, "неизвестный тип"},
	} {
		if text, failed := call(t, s, c.tool, json.RawMessage(c.arguments)); !failed || !strings.Contains(text, c.want) {
			t.Errorf("%s%s: %s", c.tool, c.arguments, text)
		}
	}
	if text, failed := call(t, s, "search", map[string]any{"query": "Запрос", "limt": 1}); failed || !strings.Contains(text, "не учтены: limt") {
		t.Error(text)
	}
}

func TestHTTP(t *testing.T) {
	s := &shelf{books: []*book{{version: "8.3.27.1606"}}}
	const list = `{"jsonrpc":"2.0","id":"а","method":"tools/list"}`
	for origin, want := range map[string]int{"": 200, "https://evil.example": 403, "http://localhost.evil.example": 403, "null": 403, "http://localhost:6274": 200} {
		if w := post(t, s, "/mcp", list, "Origin", origin); w.Code != want {
			t.Errorf("Origin %s: %d", origin, w.Code)
		}
	}
	for path, want := range map[string]int{"/mcp": 200, "/mcp/": 200, "/mcp/8.3.27": 200, "/mcp/8.3.24": 404, "/mcpx": 404, "/": 404} {
		if w := post(t, s, path, list); w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := post(t, s, "/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != 202 || w.Body.Len() > 0 {
		t.Error("уведомление", w.Code)
	}
	if w := post(t, s, "/mcp", `{`); w.Code != 400 {
		t.Error("не JSON", w.Code)
	}
	w := httptest.NewRecorder()
	if s.ServeHTTP(w, httptest.NewRequest("GET", "/mcp", nil)); w.Code != 405 {
		t.Error("GET", w.Code)
	}
	for ask, want := range map[string]string{"2025-06-18": "2025-06-18", "2099-01-01": protocols[len(protocols)-1]} {
		body := post(t, s, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+ask+`","capabilities":{"elicitation":{"form":{}}},"clientInfo":{"name":"t","version":"1"}}}`).Body.String()
		if !strings.Contains(body, `"protocolVersion":"`+want+`"`) {
			t.Error(body)
		}
	}
	var tools []struct {
		Name        string
		Description string
	}
	if err := json.Unmarshal(toolsJSON, &tools); err != nil || len(tools) != 2 {
		t.Error(err, tools)
	}
}

func TestStdio(t *testing.T) {
	var out bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\r\n" + `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if err := serveStdio(&book{}, in, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	slices.Sort(lines)
	if len(lines) != 2 || !strings.Contains(lines[0], `"id":1`) || !strings.Contains(lines[1], `"lookup"`) {
		t.Errorf("%q", lines)
	}
}

func TestRemote(t *testing.T) {
	event := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"карточка\"}]}}\n\n"))
	}))
	defer event.Close()
	own := httptest.NewServer(&shelf{books: []*book{{}}})
	defer own.Close()
	other := httptest.NewServer(http.NotFoundHandler())
	other.Close()
	const lookup = `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"lookup","arguments":{}}}`
	for url, want := range map[string]string{event.URL: "карточка", own.URL + "/mcp": "не указан обязательный параметр", own.URL: "не сервер справки", other.URL: "не отвечает"} {
		r, err := newRemote(url)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal((&book{remote: r}).handle([]byte(lookup)))
		if !strings.Contains(string(body), want) || !strings.Contains(string(body), `"id":7`) {
			t.Errorf("%s: %s", want, body)
		}
	}
	old := (&remote{own.URL + "/mcp", http.DefaultClient}).call(json.RawMessage(`{"name":"info"}`))
	if text, _ := json.Marshal(old); !strings.Contains(string(text), "2.0 или новее") {
		t.Error(string(text))
	}
	if _, err := newRemote("10.0.0.1:80"); err == nil {
		t.Error("адрес без http принят")
	}
}

func TestSetting(t *testing.T) {
	t.Setenv("SPRAVKA_SERVER_URL", "${user_config.server_url}")
	if setting("SPRAVKA_SERVER_URL") != "" {
		t.Error("незаполненная настройка расширения принята за значение")
	}
}
