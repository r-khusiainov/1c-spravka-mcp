package main

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// Разбор страниц справки. Страница — шапка с именем и статусом, затем разделы с заголовком <p class="V8SH_chapter">.

type parameter struct {
	name, typ, description string
	required               bool
}

type signature struct {
	name, description, note string
	example                 string
	parameters              []parameter
	status                  status
}

// status — устаревание, замены, версия появления и доступность.
type status struct {
	deprecated   string
	replacements []string
	since        string
	availability string
}

type parsedPage struct {
	ru, en       string
	description  string
	note         string
	example      string // код с отступами
	valueType    string // тип свойства или результата
	valueText    string
	readOnly     bool
	signatures   []signature
	listedValues [][2]string // «Значения» перечисления: русское и английское имя
	status       status
}

type pageKind int

const (
	kindMethod pageKind = iota
	kindProperty
	kindConstructor
	kindObject
	kindEnum
	kindEnumValue
)

// block — обработчик одного раздела; finish переносит разобранное в страницу.
type block interface {
	htmlHandler
	finish(p *pageParser)
}

type pageParser struct {
	kind    pageKind
	page    parsedPage
	current block
	chapter bool // внутри заголовка раздела
	err     error
}

var errUnknownChapter = errors.New("неизвестный раздел")

func parsePage(kind pageKind, source string) (parsedPage, error) {
	p := &pageParser{kind: kind, current: &nameBlock{}}
	parseHTML(source, p)
	p.finishBlock()
	return p.page, p.err
}

func (p *pageParser) finishBlock() {
	if p.current != nil {
		p.current.finish(p)
	}
}

func (p *pageParser) openTag(name string, attributes map[string]string) {
	if name == "p" && attributes["class"] == "V8SH_chapter" || name == "hr" {
		p.finishBlock()
		p.current = nil
		p.chapter = true
	} else if p.current != nil {
		p.current.openTag(name, attributes)
	}
}

func (p *pageParser) closeTag(name string) {
	if p.chapter {
		p.chapter = false
	} else if p.current != nil {
		p.current.closeTag(name)
	}
}

func (p *pageParser) text(s string) {
	if !p.chapter {
		if p.current != nil {
			p.current.text(s)
		}
		return
	}
	title := trim(s)
	p.current = p.blockFor(title)
	const variant = "Вариант синтаксиса:"
	if p.kind == kindMethod && strings.HasPrefix(s, variant) {
		p.page.signatures = append(p.page.signatures, signature{name: trim(s[len(variant):])})
	}
}

func (p *pageParser) blockFor(title string) block {
	k := p.kind
	callable := k == kindMethod || k == kindConstructor
	switch title {
	case "Описание:":
		if k == kindProperty {
			return &valueBlock{}
		}
		return &textBlock{to: func(p *pageParser, s string) { p.page.description = s }}
	case "Доступность:":
		return &textBlock{to: func(p *pageParser, s string) { p.page.status.availability = s }}
	case "Примечание:":
		if k == kindEnum || k == kindEnumValue {
			return nil
		}
		return &textBlock{to: func(p *pageParser, s string) { p.page.note = s }}
	case "Синтаксис:":
		if callable {
			return &syntaxBlock{}
		}
	case "Параметры:":
		if callable {
			return &parametersBlock{}
		}
	case "Возвращаемое значение:":
		if k == kindMethod {
			return &valueBlock{}
		}
	case "Описание варианта метода:":
		if k == kindMethod {
			return &textBlock{to: func(p *pageParser, s string) { p.signature().description = s }}
		}
	case "Использование:":
		if k == kindProperty {
			return &readOnlyBlock{}
		}
	case "Значения", "Значения:":
		if k == kindEnum {
			return &valuesBlock{}
		}
	case "Пример:":
		return &exampleBlock{}
	case "См. также:", "Использование в версии:", "Использование в интерфейсе:":
		return nil
	}
	if (callable || k == kindProperty) && !(k == kindMethod && strings.HasPrefix(title, "Вариант синтаксиса:")) {
		p.err = errUnknownChapter
	}
	return nil
}

func (p *pageParser) signature() *signature {
	if len(p.page.signatures) == 0 {
		p.page.signatures = append(p.page.signatures, signature{name: "Основная"})
	}
	return &p.page.signatures[len(p.page.signatures)-1]
}

// --- шапка: имя, «не рекомендуется», «доступен с версии»

const (
	statusNone = iota
	statusDeprecated
	statusSince
)

type nameBlock struct {
	title, heading          strings.Builder
	inTitle, inHeading      bool
	section, depth          int
	notUsed, inItem         bool
	deprecated, since, item strings.Builder
	replacements            []string
}

func (b *nameBlock) openTag(name string, attributes map[string]string) {
	class := attributes["class"]
	if name == "div" {
		if b.section != statusNone {
			b.depth++
			return
		}
		switch class {
		case "__DEPRECATED_SHOW_STYLE__":
			b.section, b.depth = statusDeprecated, 1
		case "__SINCE_SHOW_STYLE__":
			b.section, b.depth = statusSince, 1
		}
		return
	}
	if b.section != statusNone {
		switch name {
		case "p":
			b.notUsed = class == "not_used"
		case "li":
			b.inItem = true
			b.item.Reset()
		}
		return
	}
	if name == "p" {
		b.inHeading = class == "V8SH_heading"
		b.inTitle = class == "V8SH_title"
	}
}

func (b *nameBlock) closeTag(name string) {
	if b.section == statusNone {
		b.inHeading = false
		return
	}
	switch name {
	case "div":
		if b.depth--; b.depth <= 0 {
			b.section, b.depth = statusNone, 0
		}
	case "p":
		b.notUsed = false
	case "li":
		if b.inItem && b.section == statusDeprecated {
			if s := oneSpace(b.item.String()); s != "" {
				b.replacements = append(b.replacements, s)
			}
		}
		b.inItem = false
	}
}

func (b *nameBlock) text(s string) {
	switch {
	case b.section == statusDeprecated && b.inItem:
		b.item.WriteString(s)
	case b.section == statusDeprecated && b.notUsed:
		b.deprecated.WriteString(s)
	case b.section == statusSince && b.notUsed:
		b.since.WriteString(s)
	case b.section != statusNone:
	case b.inHeading:
		b.heading.WriteString(s)
	case b.inTitle:
		b.title.WriteString(s)
	}
}

var bothNames = regexp.MustCompile(`([^(]+)\s*\(([^)]+)\)`)

func (b *nameBlock) finish(p *pageParser) {
	name := b.heading.String()
	if name == "" {
		name = b.title.String()
	}
	name = trim(name)
	if name == "" {
		p.err = errors.New("на странице нет имени")
		return
	}
	p.page.ru = name
	if m := bothNames.FindStringSubmatch(name); m != nil {
		p.page.ru, p.page.en = trim(m[1]), trim(m[2])
	}
	p.page.status = status{deprecated: oneSpace(b.deprecated.String()), replacements: b.replacements, since: oneSpace(b.since.String())}
}

// --- обычный текст → разметка Markdown

type markdown struct {
	out            strings.Builder
	stack          []string
	list           int
	inList         bool
	inPre, inQuote bool
	href           string
	link           strings.Builder
}

func (m *markdown) openTag(name string, attributes map[string]string) {
	m.stack = append(m.stack, name)
	switch name {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		m.out.WriteString("\n" + strings.Repeat("#", int(name[1]-'0')) + " ")
	case "p":
		if m.out.Len() > 0 {
			m.out.WriteByte('\n')
		}
	case "br":
		m.out.WriteByte('\n')
	case "strong", "b":
		m.out.WriteString("**")
	case "em", "i":
		m.out.WriteByte('*')
	case "code":
		if !m.inPre {
			m.out.WriteByte('`')
		}
	case "pre":
		m.out.WriteString("\n```\n")
		m.inPre = true
	case "blockquote":
		m.out.WriteString("\n> ")
		m.inQuote = true
	case "ul", "ol":
		m.inList = true
		m.list++
	case "li":
		if m.inList {
			m.out.WriteString("\n" + strings.Repeat("  ", max(m.list-1, 0)) + "* ")
		}
	case "a":
		m.href = attributes["href"]
		m.link.Reset()
	}
}

func (m *markdown) closeTag(name string) {
	switch name {
	case "h1", "h2", "h3", "h4", "h5", "h6", "p":
		m.out.WriteByte('\n')
	case "strong", "b":
		m.out.WriteString("**")
	case "em", "i":
		m.out.WriteByte('*')
	case "code":
		if !m.inPre {
			m.out.WriteByte('`')
		}
	case "pre":
		m.out.WriteString("\n```\n")
		m.inPre = false
	case "blockquote":
		m.out.WriteByte('\n')
		m.inQuote = false
	case "ul", "ol":
		if m.list--; m.list == 0 {
			m.inList = false
		}
	case "a":
		if text := trim(m.link.String()); text != "" {
			if strings.HasPrefix(m.href, "v8help://") {
				m.out.WriteString("`" + text + "`")
			} else {
				m.out.WriteString("[" + text + "](" + m.href + ")")
			}
		}
		m.href = ""
		m.link.Reset()
	}
	if last := len(m.stack) - 1; last >= 0 && m.stack[last] == name {
		m.stack = m.stack[:last]
	}
}

func (m *markdown) text(s string) {
	trimmed := trim(s)
	switch {
	case trimmed == "":
	case m.inQuote:
		m.out.WriteString(trimmed)
	case m.inPre:
		m.out.WriteString(s)
	case len(m.stack) > 0 && m.stack[len(m.stack)-1] == "a":
		m.link.WriteString(s)
	default:
		m.out.WriteString(s)
	}
}

func (m *markdown) String() string { return trim(m.out.String()) }

type textBlock struct {
	markdown
	to func(p *pageParser, s string)
}

func (b *textBlock) finish(p *pageParser) { b.to(p, b.String()) }

// exampleBlock — код из раздела «Пример». Отступы в справке набраны неразрывными пробелами, обычный пробел в начале строки — вёрстка.
type exampleBlock struct{ out strings.Builder }

func (b *exampleBlock) openTag(name string, _ map[string]string) {
	if name == "br" || name == "p" {
		b.out.WriteByte('\n')
	}
}
func (b *exampleBlock) closeTag(string) {}
func (b *exampleBlock) text(s string)   { b.out.WriteString(s) }

func (b *exampleBlock) finish(p *pageParser) {
	lines := strings.Split(b.out.String(), "\n")
	for n, l := range lines {
		lines[n] = trimRight(strings.ReplaceAll(strings.TrimLeft(l, " \t"), "\u00a0", " "))
	}
	p.page.example = strings.Trim(strings.Join(lines, "\n"), "\n")
}

// --- «Тип: А, Б. Описание»

const typePrefix = "Тип:"

// typed отделяет тип от описания: тип заканчивается отдельной точкой.
type typed struct {
	markdown
	typ   strings.Builder
	state int // 0 — ждём «Тип:», 1 — тип, 2 — описание
}

func (t *typed) text(s string) {
	trimmed := trim(s)
	switch t.state {
	case 0:
		if trimmed == typePrefix {
			t.state = 1
		} else if rest, ok := strings.CutPrefix(trimmed, typePrefix); ok {
			t.state = 1
			if strings.HasSuffix(rest, ".") {
				rest = rest[:len(rest)-1]
				t.state = 2
			}
			t.typ.WriteString(trim(rest))
		}
	case 1:
		if trimmed == "." {
			t.state = 2
		} else {
			t.typ.WriteString(trimmed)
		}
	default:
		t.markdown.text(s)
	}
}

func (t *typed) openTag(name string, attributes map[string]string) {
	if t.state == 2 {
		t.markdown.openTag(name, attributes)
	}
}

func (t *typed) closeTag(name string) {
	if t.state == 2 {
		t.markdown.closeTag(name)
	}
}

type valueBlock struct{ typed }

func (b *valueBlock) finish(p *pageParser) {
	if b.typ.Len() > 0 {
		p.page.valueType, p.page.valueText = trim(b.typ.String()), b.String()
	}
}

// --- параметры

type parametersBlock struct {
	list    []parameter
	name    strings.Builder
	inName  bool
	current *parameter
	typed   *typed
}

var parameterName = regexp.MustCompile(`<([^&]+)>\s*(?:\(([^)]+)\))?`)

var endlessParameters = regexp.MustCompile(`>?,\s*\.\.\.\s*,<?`)

// endless: «Число1>,...,<ЧислоN» — так в справке записано «сколько угодно параметров» → «Число1, …, ЧислоN».
func endless(name string) string {
	if !endlessParameters.MatchString(name) {
		return name
	}
	return endlessParameters.ReplaceAllString(strings.Trim(name, "<>"), ", …, ")
}

func (b *parametersBlock) store() {
	if b.current != nil {
		b.current.typ, b.current.description = trim(b.typed.typ.String()), b.typed.String()
		b.list = append(b.list, *b.current)
	}
	b.current, b.typed = nil, &typed{}
	b.name.Reset()
}

func (b *parametersBlock) openTag(name string, attributes map[string]string) {
	if name == "div" && attributes["class"] == "V8SH_rubric" {
		b.store()
		b.inName = true
	} else if !b.inName && b.typed != nil {
		b.typed.openTag(name, attributes)
	}
}

func (b *parametersBlock) closeTag(name string) {
	if !b.inName {
		if b.typed != nil {
			b.typed.closeTag(name)
		}
		return
	}
	if m := parameterName.FindStringSubmatch(b.name.String()); m != nil {
		b.current = &parameter{name: endless(m[1]), required: m[2] != "необязательный"}
	}
	b.inName = false
}

func (b *parametersBlock) text(s string) {
	if b.inName {
		b.name.WriteString(trim(s))
	} else {
		if b.typed == nil {
			b.typed = &typed{}
		}
		b.typed.text(s)
	}
}

func (b *parametersBlock) finish(p *pageParser) {
	b.store()
	p.signature().parameters = b.list
}

// --- мелкие разделы

type noTags struct{}

func (noTags) openTag(string, map[string]string) {}
func (noTags) closeTag(string)                   {}

type syntaxBlock struct{ noTags }

func (b *syntaxBlock) text(string)          {}
func (b *syntaxBlock) finish(p *pageParser) { p.signature() }

type readOnlyBlock struct {
	noTags
	value bool
}

func (b *readOnlyBlock) text(s string)        { b.value = strings.HasPrefix(s, "Только чтение") }
func (b *readOnlyBlock) finish(p *pageParser) { p.page.readOnly = b.value }

// valuesBlock — ссылки раздела «Значения» перечисления.
type valuesBlock struct {
	link   strings.Builder
	values [][2]string
}

var enumValue = regexp.MustCompile(`^([\p{L}\p{N}_]+)\s*\(([\p{L}\p{N}_]+)\)$`)

func (b *valuesBlock) openTag(string, map[string]string) { b.link.Reset() }
func (b *valuesBlock) text(s string)                     { b.link.WriteString(s) }
func (b *valuesBlock) closeTag(name string) {
	if name != "a" {
		return
	}
	if m := enumValue.FindStringSubmatch(trim(b.link.String())); m != nil {
		b.values = append(b.values, [2]string{m[1], m[2]})
	}
	b.link.Reset()
}
func (b *valuesBlock) finish(p *pageParser) { p.page.listedValues = b.values }

func trim(s string) string { return strings.TrimSpace(s) }

func trimRight(s string) string { return strings.TrimRightFunc(s, unicode.IsSpace) }

func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }
