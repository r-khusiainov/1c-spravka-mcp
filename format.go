package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Ответы для языковой модели: каждый знак занимает её контекст. Список — строка на элемент, карточка — без повторов
// и пустой разметки, размер списков ограничен. Тексты справки в карточке не сокращаются.

const (
	notFoundText = "❌ **Не найдено:** Ничего не найдено"
	thickText    = "⚠️ Только толстый клиент (обычные формы / обычное приложение)"

	maxUnion      = 4      // вариантов типа в списках; в карточке — все
	listLimit     = 8_000  // список членов, знаков (около 2,5 тысячи токенов)
	maxEnumValues = 15     // перечисления длиннее не раскрываются в карточке метода
	maxEnums      = 5      //
	cardLimit     = 16_000 // с какой длины карточка сокращается
	findLimit     = 8_000  // ответ с find
	clipLimit     = 2_000  // сколько оставлять от одного текста сокращаемой карточки

	exampleMark = "\nЕсть пример кода: find «Пример»"
)

func aboutExample(find string) bool { return strings.HasPrefix(strings.ToLower(find), "пример") }

func length(s string) int { return utf8.RuneCountInString(s) }

func (x *index) searchResults(items []*item, more bool) string {
	if len(items) == 0 {
		return notFoundText + ". Попробуйте другие слова или имя типа; отсутствие в поиске не значит, что элемента нет в справке."
	}
	// Единственный метод или свойство — сразу карточка; у типа и перечисления она может быть огромной
	if len(items) == 1 && items[0].kind != aType {
		return x.card(items[0], "")
	}
	var b strings.Builder
	for _, i := range items {
		b.WriteString(line(i) + "\n")
	}
	b.WriteString("Подробная карточка — по имени «Тип.Член».")
	if more {
		fmt.Fprintf(&b, " Показаны первые %d, больше — через limit.", len(items))
	}
	return b.String()
}

func suggestions(items []*item) string {
	if len(items) == 0 {
		return ""
	}
	lines := make([]string, len(items))
	for n, i := range items {
		lines[n] = line(i)
	}
	return "\nВозможно, нужно:\n" + strings.Join(lines, "\n")
}

func nothing(near []*item) string {
	if len(near) == 0 {
		return notFoundText + ". Общих модулей, БСП и объектов конфигурации в справке платформы нет."
	}
	return notFoundText + suggestions(near)
}

// card — карточка элемента. Слишком длинная сокращается, find возвращает из неё только строки с этим текстом.
func (x *index) card(i *item, find string) string {
	card := x.fullCard(i)
	if find = trim(find); find != "" {
		if i.example != "" && aboutExample(find) {
			head, _, _ := strings.Cut(card, "\n")
			return head + "\n" + deprecation(i.status) + "Пример:\n" + i.example
		}
		return linesWith(card, find)
	}
	if i.example != "" {
		card += exampleMark
	}
	size := length(card)
	if i.kind == aType || size <= cardLimit {
		return card
	}
	short := x.fullCard(clipped(i))
	if length(short) > size/2 { // много небольших текстов: сокращение почти ничего не даёт
		return card
	}
	if i.example != "" {
		short += exampleMark
	}
	return fmt.Sprintf("%s\nКарточка сокращена (полная — %d знаков). Строки со словом из пропущенного: тот же запрос с find.", short, size)
}

func (x *index) fullCard(i *item) string {
	switch i.kind {
	case aType:
		return x.typeCard(i)
	case aProperty:
		return x.propertyCard(i)
	}
	return x.methodCard(i)
}

// linesWith — заголовок карточки и строки с query; за найденной строкой идут вложенные в неё.
func linesWith(card, query string) string {
	var lines []string
	for l := range strings.SplitSeq(card, "\n") {
		if trim(l) != "" {
			lines = append(lines, l)
		}
	}
	result := lines[0]
	size := length(result)
	depth, found := -1, 0
	for _, l := range lines[1:] {
		indent := len(l) - len(strings.TrimLeft(l, " \t\u00a0"))
		matches := strings.Contains(strings.ToLower(l), strings.ToLower(query))
		if !matches && (depth < 0 || indent <= depth) {
			depth = -1
			continue
		}
		if matches {
			found++
			if depth < 0 {
				depth = indent
			}
		}
		if size+length(l) > findLimit {
			return result + "\nПоказаны не все совпадения, уточните find."
		}
		l = shorten(trimRight(l), clipLimit)
		result += "\n" + l
		size += 1 + length(l)
	}
	if found == 0 {
		return result + "\n❌ В карточке нет строк с «" + query + "»."
	}
	return result
}

func clipped(i *item) *item {
	c := *i
	c.description, c.returnText, c.note = clip(i.description), clip(i.returnText), clip(i.note)
	c.signatures = make([]signature, len(i.signatures))
	for n, s := range i.signatures {
		s.description = clip(s.description)
		s.parameters = append([]parameter{}, s.parameters...)
		for k := range s.parameters {
			s.parameters[k].description = clip(s.parameters[k].description)
		}
		c.signatures[n] = s
	}
	return &c
}

// clip — начало текста целыми строками и число пропущенных строк.
func clip(text string) string {
	if length(text) <= clipLimit {
		return text
	}
	lines := strings.Split(trim(text), "\n")
	size, kept := 0, 0
	for _, l := range lines {
		n := length(l)
		if size != 0 && size+n > clipLimit {
			break
		}
		size += n + 1
		kept++
	}
	start := strings.Join(lines[:kept], "\n")
	if length(start) > clipLimit {
		start = shorten(trimRight(start), clipLimit)
	} else {
		start = trimRight(start)
	}
	skipped := 0
	for _, l := range lines[kept:] {
		if trim(l) != "" {
			skipped++
		}
	}
	if skipped == 0 {
		return start
	}
	return fmt.Sprintf("%s\n…ещё строк: %d", start, skipped)
}

func shorten(s string, limit int) string {
	if length(s) <= limit {
		return s
	}
	s = first(s, limit)
	if i := strings.LastIndex(s, " "); i >= 0 {
		s = s[:i]
	}
	return s + "…"
}

var sentenceEnd = regexp.MustCompile(`[.!?][\t\n\v\f\r ]+[А-ЯЁA-Z]`)

// brief — первая фраза описания.
func brief(text string, limit int) string {
	for l := range strings.SplitSeq(text, "\n") {
		if l = trim(l); l == "" {
			continue
		}
		if at := sentenceEnd.FindStringIndex(l); at != nil {
			l = l[:at[0]+1]
		}
		return shorten(l, limit)
	}
	return ""
}

// typeMembers — члены типа, в имени которых есть part.
func typeMembers(t *item, part string, extensions []*item) string {
	all := t.members()
	if len(all) == 0 {
		return "Тип «" + t.name + "» есть в справке, но членов у него не описано."
	}
	query := strings.ToLower(trim(part))
	var members []*item
	for _, m := range all {
		if strings.Contains(strings.ToLower(m.name), query) || strings.Contains(strings.ToLower(m.en), query) {
			members = append(members, m)
		}
	}
	more := ""
	if len(extensions) > 0 {
		more = "\nВ расширениях по виду элемента:"
		for _, m := range extensions {
			more += "\n" + line(m)
		}
	}
	if len(members) == 0 {
		return fmt.Sprintf("❌ У типа «%s» нет членов с «%s» в имени (всего членов: %d).", t.name, part, len(all)) + more
	}
	return t.name + ": " + list(t, members) + more
}

func (x *index) constructorsCard(t *item, find string) string {
	if len(t.constructors) == 0 {
		return "У типа «" + t.name + "» конструкторов в справке нет."
	}
	var examples []string
	for _, c := range t.constructors {
		if c.example != "" {
			examples = append(examples, "Новый "+t.name+"("+c.names()+")\n"+deprecation(c.status)+"Пример:\n"+c.example)
		}
	}
	if examples != nil && aboutExample(trim(find)) {
		return strings.Join(examples, "\n\n")
	}
	// Доступность обычно одинакова у всех вариантов: тогда она выводится один раз в конце
	common, same, none := t.constructors[0].status.availability, true, true
	var types []string
	for _, c := range t.constructors {
		same = same && c.status.availability == common
		none = none && c.status.availability == ""
		types = append(types, c.types()...)
	}
	var variants []string
	for _, old := range []bool{false, true} { // действующие раньше устаревших
		for _, c := range t.constructors {
			if (c.status.deprecated != "") != old {
				continue
			}
			s := "Новый " + t.name + "(" + c.names() + ")\n" + trim(c.name)
			if d := trim(c.description); d != "" {
				s += ". " + d
			}
			s += "\n" + deprecation(c.status) + parameters(c) + note(c.note)
			if same {
				c.status.availability = ""
			}
			variants = append(variants, trimRight(s+details(c.status)))
		}
	}
	result := strings.Join(variants, "\n\n")
	if same && common != "" {
		result += "\n" + trimRight(details(status{availability: common}))
	}
	if none && t.status.availability != "" { // на страницах конструкторов доступности почти никогда нет: приводится доступность типа
		result += "\nДоступность типа: " + contexts(t.status.availability)
	}
	if result += x.values(types); examples != nil {
		result += exampleMark
	}
	return result
}

func (x *index) typeCard(t *item) string {
	s := "Тип "
	if t.enum {
		s = "Перечисление "
	}
	s += t.name + "\n" + deprecation(t.status)
	if t.thickOnly() {
		s += thickText + "\n"
	}
	if d := trim(t.description); d != "" {
		s += d + "\n"
	}
	s += note(t.note) + details(t.status)
	if len(t.constructors) > 0 {
		var current, all []string
		for _, c := range t.constructors {
			text := "Новый " + t.name + "(" + c.format(maxUnion) + ")"
			all = append(all, text)
			if c.status.deprecated == "" {
				current = append(current, text)
			}
		}
		if current == nil {
			current = all
		}
		s += "Конструкторы: " + strings.Join(current, "; ") + "\n"
	}
	if members := t.members(); len(members) > 0 {
		s += list(t, members)
	}
	return trimRight(s)
}

// list — сигнатуры с описаниями → только сигнатуры → только имена, пока не уложится в предел.
func list(t *item, members []*item) string {
	counts := map[string]int{}
	usual := ""
	for _, m := range members {
		if m.status.availability != "" {
			counts[contexts(m.status.availability)]++
		}
	}
	for _, m := range members { // самая частая доступность, при равенстве — первая
		if a := contexts(m.status.availability); m.status.availability != "" && counts[a] > counts[usual] {
			usual = a
		}
	}
	head := ""
	if len(counts) > 0 {
		head = "Доступность членов, если не указано иное: " + usual + "\n"
	}
	detailed := head + sections(members, "\n", func(m *item) string { return memberLine(m, t, usual, true) })
	if length(detailed) <= listLimit {
		return detailed
	}
	signatures := head + "Описания опущены; подробная карточка — по имени «Тип.Член».\n" +
		sections(members, "\n", func(m *item) string { return memberLine(m, t, usual, false) })
	if length(signatures) <= listLimit {
		return signatures
	}
	return fmt.Sprintf("Показаны только имена (%d); сигнатуры — «%s.*часть имени*».\n", len(members), t.name) +
		sections(members, ", ", func(m *item) string {
			if m.deprecated() {
				return "⚠️" + m.name
			}
			return m.name
		})
}

func sections(members []*item, separator string, line func(*item) string) string {
	var order []string
	groups := map[string][]string{}
	for _, m := range members {
		title := "Свойства"
		switch {
		case m.kind == anEvent:
			title = "События" // у глобальных — с модулем: « (Модуль приложения)»
			if module, ok := strings.CutPrefix(m.owner, globalContext+" ("); ok {
				title += " (" + module
			}
		case m.kind == aMethod:
			title = "Методы"
		case m.isEnumValue():
			title = "Значения"
		}
		if groups[title] == nil {
			order = append(order, title)
		}
		groups[title] = append(groups[title], line(m))
	}
	for n, title := range order {
		order[n] = title + ":\n" + strings.Join(groups[title], separator)
	}
	return strings.Join(order, "\n")
}

var versionNumber = regexp.MustCompile(`\d+(\.\d+)+`)

func memberLine(m, t *item, usual string, describe bool) string {
	s := m.name + shape(m) + shortDeprecation(m.status)
	since := versionNumber.FindString(m.status.since)
	if since != "" && since != "8.0" && since != versionNumber.FindString(t.status.since) {
		s += " [с " + since + "]"
	}
	if a := m.status.availability; a != "" && contexts(a) != usual {
		s += " [" + contexts(a) + "]"
	}
	if describe {
		if d := brief(m.description, 110); d != "" {
			s += " — " + d
		}
	}
	return s
}

// line — строка поиска: вид, полное имя, сигнатура, пометки, первая фраза описания.
func line(i *item) string {
	s := map[kind]string{aMethod: "метод ", anEvent: "событие ", aProperty: "свойство ", aType: "тип "}[i.kind]
	if i.enum {
		s = "перечисление "
	}
	if i.owner != "" {
		s += i.owner + "."
	}
	s += i.name + shape(i) + shortDeprecation(i.status)
	if i.thickOnly() {
		s += " ⚠️ Только толстый клиент"
	}
	if d := brief(i.description, 140); d != "" {
		s += " — " + d
	}
	return s
}

// shape — параметры и результат метода или тип свойства.
func shape(i *item) string {
	switch i.kind {
	case aMethod, anEvent:
		variants := make([]string, len(i.signatures))
		for n, s := range i.signatures {
			variants[n] = "(" + s.format(maxUnion) + ")"
		}
		s := strings.Join(variants, " / ")
		if s == "" {
			s = "()"
		}
		if i.returns != "" {
			s += " → " + union(i.returns, maxUnion)
		}
		return s
	case aProperty:
		if i.isEnumValue() {
			return ""
		}
		s := ": " + union(i.valueType, maxUnion)
		if i.readOnly {
			s += " (чтение)"
		}
		return s
	}
	return ""
}

func (x *index) methodCard(m *item) string {
	head := m.name
	if m.owner != "" {
		head = m.owner + "." + head
	}
	if m.kind == anEvent {
		head = "Событие " + head
	}
	single := len(m.signatures) <= 1
	if single {
		names := ""
		if len(m.signatures) == 1 {
			names = m.signatures[0].names()
		}
		head += "(" + names + ")"
	}
	if m.returns != "" {
		head += " → " + union(m.returns, 0)
	}
	var b strings.Builder
	b.WriteString(head + "\n" + deprecation(m.status))
	if d := trim(m.description); d != "" {
		b.WriteString(d + "\n")
	}
	var types []string
	for _, s := range m.signatures {
		types = append(types, s.types()...)
		name, text := trim(s.name), trim(s.description)
		if !single {
			b.WriteString("\nВариант «" + s.name + "»: " + m.name + "(" + s.names() + ")")
			if text != "" {
				b.WriteString(" — " + text)
			}
			b.WriteByte('\n')
		} else {
			if name == "Основная" {
				name = ""
			}
			if name != "" && text != "" {
				name += " — "
			}
			if name+text != "" {
				b.WriteString("Вариант: " + name + text + "\n")
			}
		}
		b.WriteString(parameters(s))
	}
	if r := trim(m.returnText); r != "" {
		b.WriteString("Возвращает: " + r + "\n")
	}
	b.WriteString(note(m.note) + details(m.status))
	return trimRight(b.String()) + x.values(append(types, strings.Split(m.returns, ",")...))
}

func (x *index) propertyCard(p *item) string {
	s := p.name + ": " + union(p.valueType, 0)
	if p.owner != "" {
		s = p.owner + "." + s
	}
	if p.readOnly {
		s += " (только чтение)\n"
	} else {
		s += " (чтение и запись)\n"
	}
	s += deprecation(p.status)
	if d := trim(p.description); d != "" {
		s += d + "\n"
	}
	s = trimRight(s + note(p.note) + details(p.status))
	if p.isEnumValue() {
		return s
	}
	return s + x.values(strings.Split(p.valueType, ","))
}

// values — значения упомянутых перечислений: иначе агент пишет их по памяти (ОриентацияСтраницы.Альбом вместо Ландшафт).
func (x *index) values(types []string) string {
	result, count := "", 0
	seen := map[string]bool{}
	for _, t := range types {
		t = trim(t)
		values := x.enums[t]
		if seen[t] || len(values) == 0 || len(values) > maxEnumValues || count == maxEnums {
			continue
		}
		seen[t] = true
		count++
		names := make([]string, len(values))
		for n, v := range values {
			names[n] = v.name
			if v.deprecated() {
				names[n] = "⚠️" + v.name
			}
		}
		result += "\nЗначения " + t + ": " + strings.Join(names, ", ")
	}
	return result
}

func parameters(s signature) string {
	if len(s.parameters) == 0 {
		return ""
	}
	var result strings.Builder
	result.WriteString("Параметры («?» — необязательный):\n")
	for _, p := range s.parameters {
		result.WriteString("- " + p.mark() + " (" + union(p.typ, 0) + "): " + trim(p.description) + "\n")
	}
	return result.String()
}

func (p parameter) mark() string {
	if p.required {
		return p.name
	}
	return p.name + "?"
}

func (s signature) types() []string {
	var types []string
	for _, p := range s.parameters {
		types = append(types, strings.Split(p.typ, ",")...)
	}
	return types
}

// names — только имена: типы и описания идут следом списком.
func (s signature) names() string {
	names := make([]string, len(s.parameters))
	for n, p := range s.parameters {
		names[n] = p.mark()
	}
	return strings.Join(names, ", ")
}

// format — параметры с типами, для списков.
func (s signature) format(limit int) string {
	names := make([]string, len(s.parameters))
	for n, p := range s.parameters {
		names[n] = p.mark() + ": " + union(p.typ, limit)
	}
	return strings.Join(names, ", ")
}

// union: «Число,Строка» → «Число|Строка», чтобы варианты типа не путались со следующим параметром.
func union(types string, limit int) string {
	variants := strings.Split(types, ",")
	for n := range variants {
		variants[n] = trim(variants[n])
	}
	if limit > 0 && len(variants) > limit {
		return fmt.Sprintf("%s|…ещё %d", strings.Join(variants[:limit], "|"), len(variants)-limit)
	}
	return strings.Join(variants, "|")
}

func deprecation(s status) string {
	if s.deprecated == "" {
		return ""
	}
	text := "⚠️ " + s.deprecated
	if len(s.replacements) > 0 {
		text += " Рекомендуется использовать: `" + strings.Join(s.replacements, "`, `") + "`"
	}
	return text + "\n"
}

func shortDeprecation(s status) string {
	if s.deprecated == "" {
		return ""
	}
	if len(s.replacements) == 0 {
		return " ⚠️ не рекомендуется"
	}
	return " ⚠️ не рекомендуется, замена: " + strings.Join(s.replacements, ", ")
}

func details(s status) string {
	result := ""
	if s.since != "" {
		result = "Версия: " + strings.TrimPrefix(trim(s.since), "Доступен, начиная ") + "\n"
	}
	if s.availability != "" {
		result += "Доступность: " + trim(s.availability) + "\n"
	}
	return result
}

func note(s string) string {
	if s = trim(s); s == "" {
		return ""
	}
	return "Примечание: " + s + "\n"
}
