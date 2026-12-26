package main

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
)

type kind int

const (
	aMethod kind = iota
	anEvent
	aProperty
	aType
)

// item — метод, событие, свойство или тип. Поля, которых у вида нет, пусты.
type item struct {
	kind        kind
	name, en    string
	owner       string // тип-владелец; у типов и глобальных элементов пусто
	description string
	note        string
	example     string
	status      status

	// метод и событие
	signatures []signature
	returns    string // тип результата
	returnText string

	// свойство
	valueType string
	readOnly  bool

	// тип
	enum         bool
	tocName      string
	methods      []*item
	properties   []*item
	events       []*item
	constructors []signature
}

func (i *item) deprecated() bool { return i.status.deprecated != "" }

// thickOnly — только толстый клиент: обычные формы и обычное приложение.
func (i *item) thickOnly() bool {
	return strings.EqualFold(contexts(i.status.availability), "толстый клиент")
}

func (i *item) members() []*item {
	all := make([]*item, 0, len(i.methods)+len(i.properties)+len(i.events))
	return append(append(append(all, i.methods...), i.properties...), i.events...)
}

func (i *item) isEnumValue() bool {
	return i.kind == aProperty && i.owner != "" && i.valueType == i.owner && i.readOnly
}

// contexts — перечень из первого предложения «Доступности».
func contexts(availability string) string {
	first, _, _ := strings.Cut(availability, "\n")
	first, _, _ = strings.Cut(first, ".")
	return strings.ToLower(trim(first))
}

const globalContext = "ГлобальныйКонтекст"

type model struct {
	methods, properties []*item // глобальные
	types               []*item
}

var eventModules = []string{
	"События приложения", "Модуль приложения", "События модуля сеанса", "Модуль сеанса",
	"События обычного приложения", "Модуль обычного приложения", "События внешнего соединения", "Модуль внешнего соединения",
}

func loadModel(path string) (*model, error) {
	h, err := openHbk(path)
	if err != nil {
		return nil, err
	}
	l := &loader{h: h}
	var global *page
	var enumPages, typePages []*page
	for _, p := range h.root {
		switch {
		case p.path == "":
		case strings.Contains(p.path, "Global context.html"):
			global = p
		case p.title == "Системные наборы значений" || p.title == "Системные перечисления":
			enumPages = append(enumPages, drill(p)...)
		default:
			typePages = append(typePages, drill(p)...)
		}
	}
	if global == nil {
		return nil, errors.New("в оглавлении справки нет глобального контекста")
	}
	m := &model{}
	type moduleEvents struct {
		order  int
		events []*item
	}
	var events []moduleEvents
	for _, p := range global.children {
		if strings.Contains(p.path, "/methods/") {
			m.methods = append(m.methods, l.callables(p, aMethod, "")...)
		}
		if p.title == "Свойства" && m.properties == nil {
			m.properties = l.properties(p)
		}
		if strings.Contains(p.path, "/events/") {
			title := p.title
			if title == "" {
				title = p.ru
			}
			module, order := title, len(eventModules)
			for i := 0; i < len(eventModules); i += 2 {
				if eventModules[i] == title {
					module, order = eventModules[i+1], i
				}
			}
			events = append(events, moduleEvents{order, l.callables(p, anEvent, globalContext+" ("+module+")")})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].order < events[j].order })
	for _, p := range typePages {
		m.types = append(m.types, l.object(p))
	}
	for _, p := range enumPages {
		m.types = append(m.types, l.enum(p))
	}
	l.run()
	if l.err != nil {
		return nil, l.err
	}
	drop := func(list []*item) []*item { // страницы, которые не удалось разобрать
		result := list[:0]
		for _, i := range list {
			if i.name != "" {
				result = append(result, i)
			}
		}
		return result
	}
	m.types = drop(m.types)
	context := &item{kind: aType, name: globalContext, methods: m.methods, properties: m.properties,
		description: "Глобальный контекст: глобальные методы, свойства и события модулей приложения, сеанса и внешнего соединения."}
	for _, e := range events {
		context.events = append(context.events, drop(e.events)...)
	}
	for _, t := range m.types {
		t.events = drop(t.events)
		if t.enum {
			for _, v := range t.properties {
				v.valueType = t.name
			}
		}
	}
	disambiguate(m.types)
	for _, t := range m.types {
		for _, i := range t.members() {
			i.owner = t.name
		}
	}
	m.types = append(m.types, context)
	m.nameReplacementOwners()
	return m, nil
}

var catalogPage = regexp.MustCompile(`/catalog\d+\.html`)

func drill(base *page) []*page {
	var result []*page
	for _, p := range base.children {
		if p.path == "" {
			continue
		}
		if catalogPage.MatchString(p.path) {
			result = append(result, drill(p)...)
		} else {
			result = append(result, p)
		}
	}
	return result
}

// loader собирает задания на разбор страниц и выполняет их на всех ядрах.
type loader struct {
	h    *hbk
	jobs []func() error
	err  error
	mu   sync.Mutex
}

func (l *loader) run() {
	next := make(chan func() error, 256)
	var wait sync.WaitGroup
	for range max(runtime.NumCPU(), 2) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for job := range next {
				if err := job(); err != nil {
					l.mu.Lock()
					l.err = err
					l.mu.Unlock()
				}
			}
		}()
	}
	for _, job := range l.jobs {
		next <- job
	}
	close(next)
	wait.Wait()
}

// read ставит в очередь разбор страницы. optional: ошибка на странице события или перечисления не мешает загрузке остального.
func (l *loader) read(p *page, k pageKind, optional bool, to func(parsedPage)) {
	l.jobs = append(l.jobs, func() error {
		parsed, err := l.parse(p, k)
		if err != nil {
			if optional {
				return nil
			}
			return fmt.Errorf("страница справки %s: %w", p.path, err)
		}
		to(parsed)
		return nil
	})
}

func (l *loader) parse(p *page, k pageKind) (parsedPage, error) {
	file := l.h.files[strings.TrimPrefix(p.path, "/")]
	if file == nil {
		return parsedPage{}, errors.New("нет в архиве")
	}
	reader, err := file.Open()
	if err != nil {
		return parsedPage{}, err
	}
	defer reader.Close()
	data := make([]byte, file.UncompressedSize64)
	if _, err = io.ReadFull(reader, data); err != nil {
		return parsedPage{}, err
	}
	return parsePage(k, string(data))
}

func (i *item) fill(p parsedPage) {
	i.name, i.en, i.description, i.note, i.example, i.status = p.ru, p.en, p.description, p.note, p.example, p.status
}

func (l *loader) callables(section *page, k kind, owner string) []*item {
	var result []*item
	for _, p := range section.children {
		if k == anEvent && !strings.Contains(p.path, "/events/") {
			continue
		}
		i := &item{kind: k, owner: owner}
		result = append(result, i)
		l.read(p, kindMethod, k == anEvent, func(p parsedPage) {
			i.fill(p)
			i.signatures, i.returns, i.returnText = p.signatures, p.valueType, p.valueText
		})
	}
	return result
}

func (l *loader) properties(section *page) []*item {
	var result []*item
	for _, p := range section.children {
		if !strings.Contains(p.path, "/properties/") || strings.HasPrefix(p.ru, "<") {
			continue
		}
		i := &item{kind: aProperty}
		result = append(result, i)
		l.read(p, kindProperty, false, func(p parsedPage) {
			i.fill(p)
			i.description, i.valueType, i.readOnly = p.valueText, p.valueType, p.readOnly
		})
	}
	return result
}

func (l *loader) object(p *page) *item {
	t := &item{kind: aType, tocName: p.ru}
	l.read(p, kindObject, false, t.fill)
	for _, section := range p.children {
		switch section.title {
		case "Свойства":
			t.properties = l.properties(section)
		case "Методы":
			t.methods = l.callables(section, aMethod, "")
		case "События":
			t.events = l.callables(section, anEvent, "")
		case "Конструкторы":
			t.constructors = nil
			pages := make([]*page, 0, len(section.children))
			for _, c := range section.children {
				if strings.Contains(c.path, "/ctors/") {
					pages = append(pages, c)
				}
			}
			t.constructors = make([]signature, len(pages))
			for n, c := range pages {
				to := &t.constructors[n]
				l.read(c, kindConstructor, false, func(p parsedPage) {
					*to = signature{name: p.ru, description: p.description, note: p.note, example: p.example, status: p.status}
					if len(p.signatures) > 0 {
						to.parameters = p.signatures[0].parameters
					}
				})
			}
		}
	}
	return t
}

func (l *loader) enum(p *page) *item {
	t := &item{kind: aType, enum: true, tocName: p.ru}
	var pages []*page
	for _, c := range p.children { // у части перечислений значения лежат уровнем ниже, в разделе «Свойства»
		if strings.Contains(c.path, "/properties/") {
			pages = append(pages, c)
			continue
		}
		for _, v := range c.children {
			if strings.Contains(v.path, "/properties/") {
				pages = append(pages, v)
			}
		}
	}
	l.jobs = append(l.jobs, func() error {
		parsed, err := l.parse(p, kindEnum)
		if err != nil {
			return nil
		}
		known := map[string]bool{}
		for _, v := range pages {
			value, err := l.parse(v, kindEnumValue)
			if err != nil {
				return nil
			}
			i := &item{kind: aProperty, readOnly: true}
			i.fill(value)
			known[strings.ToLower(i.name)] = true
			t.properties = append(t.properties, i)
		}
		// У некоторых перечислений (СпособSMTPАутентификации) значения названы на странице, но своих страниц не имеют
		for _, names := range parsed.listedValues {
			if !known[strings.ToLower(names[0])] {
				t.properties = append(t.properties, &item{kind: aProperty, readOnly: true, name: names[0], en: names[1]})
			}
		}
		t.fill(parsed)
		t.note = ""
		return nil
	})
	return t
}

// disambiguate даёт одноимённым типам разные имена: «ЭлементыФормы» и «ЭлементыФормы (Толстый клиент)».
// Прежнее имя остаётся у типа с более широкой доступностью.
func disambiguate(types []*item) {
	used := map[string]bool{}
	groups := map[string][]*item{}
	var order []string
	for _, t := range types {
		key := strings.ToLower(t.name)
		if !used[key] {
			used[key] = true
			order = append(order, key)
		}
		groups[key] = append(groups[key], t)
	}
	for _, key := range order {
		group := groups[key]
		if len(group) < 2 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool {
			a, b := group[i], group[j]
			if x, y := availabilityWidth(a), availabilityWidth(b); x != y {
				return x > y
			}
			if x, y := deprecatedShare(a), deprecatedShare(b); x != y {
				return x < y
			}
			sameName := func(t *item) bool { return t.tocName == "" || strings.EqualFold(t.tocName, t.name) }
			return sameName(a) && !sameName(b)
		})
		primary := group[0]
		var names []string
		for n, t := range group[1:] {
			suffix, toc := availabilitySuffix(t), trim(t.tocName)
			var name, note string
			switch {
			case suffix != "" && suffix != availabilitySuffix(primary):
				name, note = t.name+" ("+suffix+")", "Одноимённый тип с более широкой доступностью: `"+primary.name+"`."
			case strings.Contains(toc, "#&^@") && t.en != "": // в 8.5.1 к повторному имени в оглавлении приписан мусор «#&^@^%&*^#1»
				name, note = t.name+" ("+t.en+")", "Одноимённый тип: `"+primary.name+"` ("+primary.en+")."
			case toc != "" && !strings.EqualFold(toc, t.name) && !used[strings.ToLower(toc)]:
				name, note = toc, "Имя из оглавления справки; страница справки общая с типом `"+primary.name+"`."
			case deprecatedShare(t) > deprecatedShare(primary):
				name, note = t.name+" (устаревший вариант)", "Актуальный вариант: `"+primary.name+"`."
			default:
				name, note = fmt.Sprintf("%s (вариант %d)", t.name, n+2), "Одноимённый тип: `"+primary.name+"`."
			}
			base := name
			for k := 2; used[strings.ToLower(name)]; k++ {
				name = fmt.Sprintf("%s (%d)", base, k)
			}
			used[strings.ToLower(name)] = true
			t.name = name
			t.description = trimRight(t.description) + "\n\nПереименован из-за одноимённого типа в справке. " + note
			names = append(names, "`"+name+"`")
		}
		primary.description = trimRight(primary.description) + "\n\nЕсть одноимённый тип: " + strings.Join(names, ", ") + "."
	}
}

func deprecatedShare(t *item) float64 {
	count, total := 0, 1
	if t.deprecated() {
		count++
	}
	for _, m := range t.members() {
		total++
		if m.deprecated() {
			count++
		}
	}
	return float64(count) / float64(total)
}

func availabilityWidth(t *item) int {
	count := 0
	for _, part := range strings.Split(contexts(t.status.availability), ",") {
		if trim(part) != "" {
			count++
		}
	}
	return count
}

func availabilitySuffix(t *item) string {
	first, _, _ := strings.Cut(t.status.availability, "\n")
	first, _, _ = strings.Cut(first, ".")
	first = trim(first)
	if runes := []rune(first); len(runes) > 80 {
		first = string(runes[:80])
		if i := strings.LastIndex(first, ","); i >= 0 {
			first = first[:i]
		}
		return trim(first) + "…"
	}
	return first
}

// nameReplacementOwners уточняет замену с тем же именем: «ПодробноеПредставлениеОшибки» →
// «ОбработкаОшибок.ПодробноеПредставлениеОшибки».
func (m *model) nameReplacementOwners() {
	for _, method := range m.methods {
		for n, replacement := range method.status.replacements {
			if !strings.EqualFold(replacement, method.name) {
				continue
			}
			var owners []*item
			for _, t := range m.types {
				if t.name == globalContext {
					continue
				}
				for _, other := range t.methods {
					if strings.EqualFold(other.name, method.name) && !other.deprecated() {
						owners = append(owners, t)
						break
					}
				}
			}
			if len(owners) != 1 {
				continue
			}
			owner := owners[0].name
			for _, p := range m.properties {
				if p.valueType == owner {
					owner = p.name
					break
				}
			}
			method.status.replacements[n] = owner + "." + replacement
		}
	}
}
