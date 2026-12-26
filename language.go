package main

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Язык запросов и операторы встроенного языка описаны в отдельных файлах рядом с основной справкой.
// Файлов может не быть: тогда сервер отвечает только по shcntx_ru.hbk.

const (
	queryFile      = "shquery_ru.hbk"
	statementsFile = "shlang_ru.hbk"

	queryLanguage = "Язык запросов"
	codeLanguage  = "Встроенный язык"
)

// topic — страница о функции, операторе или ключевом слове.
type topic struct {
	book  string
	title string
	words [][2]string // ключевые слова страницы: русское и английское написание
	text  string
}

type language struct {
	topics []*topic
	names  map[string][]*topic
}

func loadLanguage(folder string) *language {
	l := &language{names: map[string][]*topic{}}
	files, _ := os.ReadDir(folder)
	for _, b := range []struct {
		file, title string
		load        func(*hbk, *language) error
	}{{queryFile, queryLanguage, loadQueryLanguage}, {statementsFile, codeLanguage, loadStatements}} {
		path := ""
		for _, f := range files {
			if strings.EqualFold(f.Name(), b.file) {
				path = filepath.Join(folder, f.Name())
			}
		}
		if path == "" {
			log.Printf("%s: нет файла %s в каталоге %s", b.title, b.file, folder)
			continue
		}
		before := len(l.topics)
		h, err := openHbk(path)
		if err == nil {
			err = b.load(h, l)
		}
		if err != nil { // основная справка важнее: без этого файла сервер продолжает работать
			log.Printf("%s: справка не загружена: %v", b.title, err)
			continue
		}
		log.Printf("%s: страниц %d", b.title, len(l.topics)-before)
	}
	return l
}

func (l *language) find(name string) []*topic {
	if l == nil {
		return nil
	}
	return l.names[topicKey(name)]
}

var dots = regexp.MustCompile(`\s*(…|\.\.\.)\s*`)

// topicKey: «РАЗНОСТЬДАТ(Дата1, Дата2, ДЕНЬ)» → «разностьдат», «ИТОГИ … ПО» → «итоги по».
func topicKey(name string) string {
	if at := strings.Index(name, "("); at > 0 {
		name = name[:at]
	}
	if strings.HasPrefix(name, "#") || strings.HasPrefix(name, "&") { // «#Если Сервер Тогда»
		name, _, _ = strings.Cut(name, " ")
	}
	return strings.ToLower(oneSpace(dots.ReplaceAllString(strings.TrimRight(name, " ;"), " ")))
}

func (l *language) name(name string, t *topic) {
	key := topicKey(name)
	if slices.Contains(l.names[key], t) {
		return
	}
	if key != "" {
		l.names[key] = append(l.names[key], t)
	}
}

// both даёт странице пару написаний; «СГРУППИРОВАТЬ ПО» находится и без «ПО».
func (l *language) both(ru, en string, t *topic) {
	t.words = append(t.words, [2]string{ru, en})
	l.name(ru, t)
	l.name(en, t)
	for _, short := range []string{strings.TrimSuffix(topicKey(ru), " по"), strings.TrimSuffix(topicKey(en), " by"), strings.TrimSuffix(topicKey(en), " on")} {
		if len(l.names[short]) == 0 {
			l.name(short, t)
		}
	}
}

func walk(pages []*page, visit func(*page)) {
	for _, p := range pages {
		visit(p)
		walk(p.children, visit)
	}
}

func (p *page) name() string {
	if p.ru != "" {
		return trim(p.ru)
	}
	return trim(p.title)
}

// pages читает страницы оглавления, каждую один раз.
func (l *language) pages(h *hbk, book string) (map[string]*topic, error) {
	byPath := map[string]*topic{}
	var failed error
	walk(h.root, func(p *page) {
		path := strings.TrimPrefix(p.path, "/")
		if byPath[path] != nil || h.files[path] == nil {
			return
		}
		source, err := h.read(path)
		if err != nil {
			failed = err
			return
		}
		title, text := plainPage(source)
		if title == "" {
			title = p.name()
		}
		t := &topic{book: book, title: title, text: text}
		byPath[path] = t
		l.topics = append(l.topics, t)
	})
	if failed == nil && len(byPath) == 0 {
		failed = errors.New("в оглавлении нет страниц")
	}
	return byPath, failed
}

const keywordsPage = "present.html" // таблица «русское написание — английское написание»

var (
	optionalWord  = regexp.MustCompile(`\[([^\]]*)\]\s*`)
	statementName = regexp.MustCompile(`^(?:Предложение|Секция) ([А-ЯЁ]{2,}(?: [А-ЯЁ]{2,})*)`)
	functionTitle = regexp.MustCompile(`^Функция (\p{L}+) ?\((\p{L}+)\)$`)
	latinName     = regexp.MustCompile(`^[A-Za-z]+[0-9]*$`)
	properName    = regexp.MustCompile(`^[A-ZА-ЯЁ][\p{L}\p{N}]*(?: [А-ЯЁA-Z]+)*$`)
)

func loadQueryLanguage(h *hbk, l *language) error {
	byPath, err := l.pages(h, queryLanguage)
	if err != nil {
		return err
	}
	if h.files[keywordsPage] != nil {
		source, err := h.read(keywordsPage)
		if err != nil {
			return err
		}
		var table cells
		parseHTML(source, &table)
		for _, row := range table.rows {
			for i := range row {
				row[i].text = oneSpace(row[i].text)
			}
			if len(row) != 2 || row[0].path == "" && row[1].path == "" {
				continue
			}
			t := byPath[row[0].path]
			if t == nil {
				t = byPath[row[1].path]
			}
			if t != nil {
				l.both(row[0].text, trim(optionalWord.ReplaceAllString(row[1].text, "")), t)
			}
		}
	}
	for path, file := range h.files { // функции Tan в оглавлении 8.3.27 нет, а страница есть
		if byPath[path] != nil || !latinName.MatchString(path) || file.FileInfo().IsDir() {
			continue
		}
		source, err := h.read(path)
		if err != nil {
			return err
		}
		if title, text := plainPage(source); strings.HasPrefix(title, "Функция ") {
			t := &topic{book: queryLanguage, title: title, text: text}
			l.topics = append(l.topics, t)
			l.both(strings.TrimPrefix(title, "Функция "), path, t)
		}
	}
	for _, t := range l.topics { // «Функция СтрНайти(StrFind)»: функций работы со строками в таблице нет
		if m := functionTitle.FindStringSubmatch(t.title); m != nil && len(t.words) == 0 {
			l.both(m[1], m[2], t)
		}
	}
	// Остальные имена — из оглавления: ЛЕВОЕ ВНЕШНЕЕ СОЕДИНЕНИЕ, Cos, В ИЕРАРХИИ
	inKeywords := false
	var visit func(p *page)
	visit = func(p *page) {
		path := strings.TrimPrefix(p.path, "/")
		was := inKeywords
		inKeywords = was || p.name() == "Ключевые слова и функции"
		if t := byPath[path]; t != nil {
			name := p.name()
			if m := statementName.FindStringSubmatch(name); m != nil {
				name = m[1]
			} else if !inKeywords {
				name = ""
			}
			for _, variant := range []string{optionalWord.ReplaceAllString(name, "$1 "), optionalWord.ReplaceAllString(name, "")} {
				variant = trim(dots.ReplaceAllString(variant, " "))
				if !properName.MatchString(variant) || len(l.find(variant)) > 0 {
					continue
				}
				l.name(variant, t)
				if len(t.words) == 0 && strings.HasPrefix(t.title, "Функция ") { // Cos, Sqrt: заголовок без английского имени
					t.words = append(t.words, [2]string{variant, path})
					l.name(path, t)
				}
			}
		}
		for _, child := range p.children {
			visit(child)
		}
		inKeywords = was
	}
	for _, p := range h.root {
		visit(p)
	}
	return nil
}

// term — ключевое слово в тексте страницы: «КонецПопытки (EndTry)», «&НаКлиенте (&AtClient) — …».
var term = regexp.MustCompile(`(?m)^(?:\* )?([#&]?[А-ЯЁ][\p{L}]*)\s*\(\s*([#&]?[A-Z][A-Za-z]*)\s*\)`)

// annotation — «&Перед("Имя метода")/&Before("Имя метода")».
var annotation = regexp.MustCompile(`(&[А-ЯЁ]\p{L}*)\([^)]*\)\s*/\s*(&[A-Z][A-Za-z]*)\(`)

// innerWords — слова внутри конструкций: их английских написаний на страницах нет.
var innerWords = []struct{ path, words string }{
	{"struct_TryCatch", "Исключение=Except КонецПопытки=EndTry"},
	{"struct_IfThenElif", "Тогда=Then ИначеЕсли=ElsIf Иначе=Else КонецЕсли=EndIf"},
	{"struct_While", "Цикл=Do КонецЦикла=EndDo Прервать=Break Продолжить=Continue"},
	{"def_Proc", "КонецПроцедуры=EndProcedure Экспорт=Export Знач=Val Асинх=Async"},
	{"def_Func", "КонецФункции=EndFunction Возврат=Return"},
}

func loadStatements(h *hbk, l *language) error {
	byPath, err := l.pages(h, codeLanguage)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var order []string
	walk(h.root, func(p *page) {
		path := strings.TrimPrefix(p.path, "/")
		if t := byPath[path]; t != nil && !seen[path] {
			seen[path] = true
			order = append(order, path)
			ru, en := strings.TrimPrefix(t.title, "Оператор "), ""
			if m := bothNames.FindStringSubmatch(ru); m != nil && !strings.HasPrefix(ru, "?") && !strings.HasPrefix(ru, "[") {
				ru, en = trim(m[1]), trim(m[2])
			}
			ru, _, _ = strings.Cut(ru, " (")
			l.both(ru, en, t)
			if en == "" {
				t.words = nil
			}
		}
	})
	// Слова из текста страниц — только если для них нет своей страницы. Препроцессор и директивы последними:
	// «И», «ИЛИ», «НЕ» нужны как логические операции.
	late := map[string]int{"Pragma": 1, "Instructions": 2}
	sort.SliceStable(order, func(a, b int) bool { return late[order[a]] < late[order[b]] })
	own := map[string]bool{}
	for key, topics := range l.names {
		for _, t := range topics {
			own[key] = own[key] || t.book == codeLanguage
		}
	}
	for _, inner := range innerWords {
		t := byPath[inner.path]
		if t == nil {
			continue
		}
		for pair := range strings.FieldsSeq(inner.words) {
			ru, en, _ := strings.Cut(pair, "=")
			if !strings.Contains(t.text, ru) {
				continue
			}
			for _, name := range []string{ru, en} {
				if key := topicKey(name); !own[key] {
					own[key] = true
					l.name(name, t)
				}
			}
			t.words = append(t.words, [2]string{ru, en})
		}
	}
	for _, path := range order {
		t := byPath[path]
		for _, m := range append(term.FindAllStringSubmatch(t.text, -1), annotation.FindAllStringSubmatch(t.text, -1)...) {
			added := false
			for _, name := range m[1:] {
				if key := topicKey(name); !own[key] {
					own[key], added = true, true
					l.name(name, t)
				}
				if bare := topicKey(strings.TrimPrefix(name, "&")); !own[bare] { // НаСервереБезКонтекста без «&»
					own[bare] = true
					l.name(bare, t)
				}
			}
			if added {
				t.words = append(t.words, [2]string{m[1], m[2]})
			}
		}
	}
	return nil
}

func (h *hbk) read(path string) (string, error) {
	file, err := h.files[path].Open()
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	return strings.TrimPrefix(string(data), "\uFEFF"), err
}

// --- ответы

const maxWords = 12

func (t *topic) card(find string) string {
	s := t.book + ": " + t.title + "\n"
	if w := t.wordsLine(); w != "" {
		s += "Ключевые слова: " + w + "\n"
	}
	s = trimRight(s + t.text)
	if find = trim(find); find != "" && !aboutExample(find) { // примеры уже есть в тексте страницы, а страницы короткие
		return linesWith(s, find)
	}
	return s
}

// wordsLine — «ПОДОБНО = LIKE; СПЕЦСИМВОЛ = ESCAPE»; пусто, если всё уже видно из заголовка.
func (t *topic) wordsLine() string {
	if len(t.words) == 0 || len(t.words) > maxWords {
		return ""
	}
	title := strings.ToLower(t.title)
	if w := t.words[0]; len(t.words) == 1 && strings.Contains(title, strings.ToLower(w[0])) && strings.Contains(title, strings.ToLower(w[1])) {
		return ""
	}
	words := make([]string, len(t.words))
	for i, w := range t.words {
		words[i] = w[0] + " = " + w[1]
		if w[1] == "" || strings.EqualFold(w[0], w[1]) {
			words[i] = w[0]
		}
	}
	return strings.Join(words, "; ")
}

func (t *topic) line() string {
	s := strings.ToLower(t.book) + ": " + t.title
	if w := t.wordsLine(); w != "" {
		s += " (" + w + ")"
	}
	text := t.text
	for l := range strings.SplitSeq(t.text, "\n") { // первая фраза, а не «Синтаксис:» и не запись вызова
		if length(l) > 30 && strings.Contains(l, " ") && strings.ContainsAny(l[len(l)-1:], ".:;") && !strings.Contains(l, "синтаксиса") {
			text = l
			break
		}
	}
	if d := brief(text, 140); d != "" {
		s += " — " + d
	}
	return s
}

// withLanguage дополняет карточку платформы страницами о языке: Год, Лев, СтрНайти есть и в коде, и в запросах.
func (x *index) withLanguage(name, find string) string {
	topics := x.language.find(name)
	if len(topics) == 0 {
		card := x.cardByName(name, find)
		if strings.HasPrefix(card, notFoundText) {
			card += topicLines(x.language.similar(name))
		}
		return card
	}
	var cards []string
	if x.global(name, aMethod) != nil || x.global(name, aProperty) != nil || len(x.names.candidates(name)) > 0 {
		cards = append(cards, x.cardByName(name, find))
	}
	for _, t := range topics {
		cards = append(cards, t.card(find))
	}
	if members := x.membersNamed(name); len(cards) == len(topics) && len(members) > 0 { // «Выполнить» — оператор, но есть и Запрос.Выполнить
		cards[len(cards)-1] += "\n\nТакое имя есть и у членов типов:\n" + strings.TrimPrefix(suggestions(members[:min(len(members), 3)]), "\nВозможно, нужно:\n")
	}
	return strings.Join(cards, separator)
}

func topicLines(topics []*topic) string {
	var s strings.Builder
	for _, t := range topics {
		s.WriteString("\n" + t.line())
	}
	return s.String()
}

// withTopics добавляет к ответу search страницы о языке. Найденное в основной справке не меняется.
func (x *index) withTopics(text, query string, filter *kind, empty bool) string {
	exact := x.language.find(query)
	topics := exact
	if len(topics) == 0 && filter == nil && !x.known(query) { // «Внешнее соединение» — имя типа
		if exact = x.language.joined(query); len(exact) == 0 {
			topics = x.language.search(query)
		} else {
			topics = exact
		}
	}
	if len(topics) == 0 {
		return text
	}
	lines := strings.TrimPrefix(topicLines(topics[:min(len(topics), 3)]), "\n")
	switch {
	case empty && len(exact) == 1:
		return exact[0].card("")
	case len(exact) > 0 && !x.known(query):
		// «Точного имени нет» здесь неверно: оно есть в справке языка
		if head, rest, ok := strings.Cut(text, "» в справке нет. Близкое:\n"); ok && !strings.Contains(head, "\n") {
			text = rest
		}
		return lines + "\n\nВ справке по API платформы близкое:\n" + text
	case empty:
		return lines + "\nСтраница целиком — lookup по ключевому слову."
	}
	return text + "\n\nВ справке по языку:\n" + lines
}

// similar — ключевые слова на расстоянии одной-двух правок.
func (l *language) similar(name string) []*topic {
	key := []rune(topicKey(name))
	if l == nil || len(key) < 5 || strings.Contains(name, ".") {
		return nil
	}
	limit := 2
	if len(key) < 8 {
		limit = 1
	}
	var names []string
	for candidate := range l.names {
		switch d := distance(key, []rune(candidate), limit); {
		case d < limit:
			limit, names = d, []string{candidate}
		case d == limit:
			names = append(names, candidate)
		}
	}
	sort.Strings(names)
	var found []*topic
	seen := map[*topic]bool{}
	for _, n := range names {
		for _, t := range l.names[n] {
			if !seen[t] {
				seen[t] = true
				found = append(found, t)
			}
		}
	}
	return found[:min(len(found), 3)]
}

// Слова, которые говорят о самом языке, а не о том, что ищут.
var languageWords = set(stems("запрос запросе запроса запросов язык языка языке оператор операторы функция функции ключевое слово")...)

// joined: «разность дат в запросе» → РАЗНОСТЬДАТ, «сгруппировать по» → само это имя.
func (l *language) joined(query string) []*topic {
	if l == nil {
		return nil
	}
	var words []string
	for w := range strings.FieldsSeq(strings.ToLower(query)) {
		if s := stems(w); len(s) > 0 && !languageWords[s[0]] {
			words = append(words, w)
		}
	}
	if len(words) < 2 && len(words) == len(strings.Fields(query)) {
		return nil
	}
	for _, between := range []string{"", " "} {
		if found := l.find(strings.Join(words, between)); len(found) > 0 {
			return found
		}
	}
	return nil
}

// search ищет по словам: все слова запроса должны быть на странице, и хотя бы половина — в заголовке или первой фразе.
func (l *language) search(query string) []*topic {
	if l == nil || !strings.Contains(trim(query), " ") { // ЗаписьТекста — имя, а не слова
		return nil
	}
	var words []string
	for _, w := range stems(query) {
		if !languageWords[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return nil
	}
	type scored struct {
		t     *topic
		value int
	}
	var found []scored
	for _, t := range l.topics {
		var head strings.Builder
		head.WriteString(t.title + " " + firstLine(t.text))
		for _, w := range t.words {
			head.WriteString(" " + w[0] + " " + w[1])
		}
		inHead, inText := set(stems(head.String())...), set(stems(t.text)...)
		value := 0
		for _, w := range words {
			switch {
			case inHead[w]:
				value++
			case !inText[w]:
				value = -len(words)
			}
		}
		if value > 0 && value*2 >= len(words) {
			found = append(found, scored{t, value})
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return found[a].value > found[b].value })
	var topics []*topic
	for _, f := range found[:min(len(found), 3)] {
		topics = append(topics, f.t)
	}
	return topics
}

// --- страницы

type cell struct{ text, path string }

// cells собирает строки таблиц: текст ячейки и страница, на которую она ссылается.
type cells struct {
	rows   [][]cell
	inCell bool
}

func (c *cells) openTag(name string, attributes map[string]string) {
	switch name {
	case "tr":
		c.rows = append(c.rows, nil)
	case "td":
		if n := len(c.rows); n > 0 {
			c.rows[n-1] = append(c.rows[n-1], cell{})
			c.inCell = true
		}
	case "a":
		if !c.inCell {
			return
		}
		row := c.rows[len(c.rows)-1]
		path := attributes["href"][strings.LastIndex(attributes["href"], "/")+1:]
		row[len(row)-1].path, _, _ = strings.Cut(path, "#")
	}
}

func (c *cells) closeTag(name string) {
	if name == "td" {
		c.inCell = false
	}
}

func (c *cells) text(s string) {
	if c.inCell {
		row := c.rows[len(c.rows)-1]
		row[len(row)-1].text += s
	}
}

// plain — страница обычным текстом: абзац — строка, строка таблицы — «ячейка | ячейка».
type plain struct {
	title  strings.Builder
	out    strings.Builder
	skip   int // <head>, <style>, <script>
	header int // <h1>
	cells  int // вложенность ячеек: внутри них переводов строк нет
}

func (p *plain) newLine() {
	if p.cells > 0 {
		p.out.WriteByte(' ')
	} else {
		p.out.WriteByte('\n')
	}
}

func (p *plain) openTag(name string, _ map[string]string) {
	switch name {
	case "head", "style", "script":
		p.skip++
	case "h1":
		p.header++
	case "p", "div", "br", "h2", "h3", "h4", "h5", "h6", "blockquote", "table", "ul", "ol", "hr", "pre":
		p.newLine()
	case "tr":
		if p.cells == 0 {
			p.newLine()
		}
	case "li":
		p.newLine()
		p.out.WriteString("* ")
	case "td", "th":
		p.cells++
	}
}

func (p *plain) closeTag(name string) {
	switch name {
	case "head", "style", "script":
		p.skip--
	case "h1":
		p.header--
	case "td", "th":
		p.cells--
		p.out.WriteString(" | ")
	case "p", "div", "h2", "h3", "h4", "h5", "h6", "table", "ul", "ol", "pre":
		p.newLine()
	}
}

func (p *plain) text(s string) {
	switch {
	case p.skip > 0:
	case p.header > 0:
		p.title.WriteString(s + " ")
	default:
		p.out.WriteString(s)
	}
}

var (
	preformatted = regexp.MustCompile(`(?is)<pre.*?</pre>`)
	lineBreak    = regexp.MustCompile(`\r?\n`)
)

func plainPage(source string) (title, text string) {
	// Разбор HTML отбрасывает переводы строк исходника: в примерах кода они нужны, в остальном тексте это пробел
	source = preformatted.ReplaceAllStringFunc(source, func(s string) string { return lineBreak.ReplaceAllString(s, "<br>") })
	p := &plain{}
	parseHTML(lineBreak.ReplaceAllString(source, " "), p)
	title = strings.TrimSuffix(oneSpace(p.title.String()), ":")
	var lines []string
	for l := range strings.SplitSeq(p.out.String(), "\n") {
		l = strings.TrimSuffix(oneSpace(l), " |")
		low := strings.ToLower(l)
		if strings.Trim(l, "| *") == "" || low == "методическая информация" || strings.HasPrefix(low, "см. также") || len(lines) == 0 && strings.EqualFold(oneSpace(l), title) {
			continue
		}
		lines = append(lines, l)
	}
	return title, strings.Join(lines, "\n")
}
