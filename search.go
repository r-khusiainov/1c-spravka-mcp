package main

import (
	"fmt"
	"sort"
	"strings"
)

func only(k kind) *kind { return &k }

type hit struct {
	item     *item
	priority int // меньше — выше
	matched  int // сколько слов запроса вошло в имя типа
}

// search — поиск для инструмента search: точные имена, «Тип Член», начало имени, слова описания, опечатки.
func (x *index) search(query string, filter *kind, limit int) []*item {
	original := query
	query = x.normalize(query)
	words := strings.Fields(query)
	if len(words) == 0 {
		return nil
	}
	var hits []hit
	add := func(items []*item, priority int) {
		for _, i := range items {
			hits = append(hits, hit{i, priority, 0})
		}
	}
	if len(words) > 1 {
		if filter == nil || *filter == aType {
			hits = append(hits, x.joined(words)...)
		}
		hits = append(hits, x.typeMember(words, filter)...)
	}
	for _, k := range []kind{aMethod, aProperty, aType} {
		if filter != nil && *filter != k {
			continue
		}
		if k == aType {
			add(x.names.candidates(query), 0)
		}
		add(x.sorted[k].find(query), 3)
	}
	for _, i := range x.exactName(query, filter) {
		priority := 2
		if i.owner == "" {
			priority = 0
		}
		add([]*item{i}, priority)
	}
	// Значение перечисления (HS256) — только если с таким именем больше ничего нет: «Авто» есть у десятков перечислений
	if len(hits) == 0 && (filter == nil || *filter == aProperty) {
		add(x.enumValues[strings.ToLower(trim(query))], 2)
	}
	// К точному совпадению одного слова посторонние элементы не добавляются
	if len(words) > 1 || len(hits) == 0 {
		add(x.text(original, filter), 4)
	}
	if len(words) == 1 {
		weak := true
		for _, h := range hits {
			weak = weak && h.priority >= 4
		}
		if weak {
			add(x.similar(query, filter), 3)
		}
	}
	// Элементы обычных форм (только толстый клиент) ниже: новая разработка ведётся на управляемых
	thick := func(h hit) int {
		if h.priority < 4 && h.item.thickOnly() {
			return 1
		}
		return 0
	}
	sort.SliceStable(hits, func(a, b int) bool {
		p, q := hits[a], hits[b]
		if p.priority != q.priority {
			return p.priority < q.priority
		}
		if x, y := thick(p), thick(q); x != y {
			return x < y
		}
		return p.matched > q.matched
	})
	type id struct {
		kind        kind
		owner, name string
	}
	seen := map[id]bool{}
	var found []*item
	for _, h := range hits {
		key := id{h.item.kind, h.item.owner, h.item.name}
		if key.kind == anEvent {
			key.kind = aMethod
		}
		if !seen[key] {
			seen[key] = true
			found = append(found, h.item)
		}
	}
	found = found[:min(len(found), limit)]
	if filter == nil { // глобальное событие по точному имени — первым
		for _, e := range x.types[len(x.types)-1].events {
			if strings.EqualFold(e.name, trim(original)) {
				result := []*item{e}
				for _, i := range found {
					if i != e {
						result = append(result, i)
					}
				}
				return result[:min(len(result), limit)]
			}
		}
	}
	return found
}

// normalize: «Запрос.Выполнить» — то же, что «Запрос Выполнить»; имена типов с точкой не меняются.
func (x *index) normalize(query string) string {
	query = trim(query)
	dot := strings.LastIndex(query, ".")
	if dot < 0 || x.names.known(query) || len(x.names.candidates(query)) > 0 && x.shortMember(query) == nil {
		return strings.ToLower(query)
	}
	if len(x.names.owners(query[:dot])) > 0 {
		query = query[:dot] + " " + query[dot+1:]
	} else {
		query = strings.ReplaceAll(query, ".", " ")
	}
	return strings.ToLower(trim(query))
}

// joined ищет тип по склеенным словам: «таблица значений» → ТаблицаЗначений.
func (x *index) joined(words []string) []hit {
	variants := []string{strings.Join(words, "")}
	for i := 0; i+1 < len(words); i++ {
		variants = append(variants, words[i]+words[i+1])
	}
	if len(words) > 2 {
		variants = append(variants, words[0]+words[len(words)-1])
	}
	var hits []hit
	seen := map[string]bool{}
	for _, variant := range variants {
		if seen[variant] {
			continue
		}
		seen[variant] = true
		matched := 0
		for _, w := range words {
			if strings.Contains(variant, w) {
				matched++
			}
		}
		for _, t := range x.sorted[aType].find(variant) {
			hits = append(hits, hit{t, 1, matched})
		}
	}
	return hits
}

// typeMember разбирает «Тип Член», начиная с самого длинного имени типа.
func (x *index) typeMember(words []string, filter *kind) []hit {
	for end := len(words) - 1; end >= 1; end-- {
		owners := x.names.owners(strings.Join(words[:end], " "))
		if len(owners) == 0 {
			continue
		}
		name := strings.Join(words[end:], " ")
		var hits []hit
		for _, owner := range owners {
			for _, m := range owner.members() {
				ru, en := strings.ToLower(m.name), strings.ToLower(m.en)
				if !m.is(filter) || !strings.Contains(ru, name) && !strings.Contains(en, name) {
					continue
				}
				priority := 2
				if ru == name || en == name {
					priority = -1
				}
				hits = append(hits, hit{m, priority, 0})
			}
		}
		return hits
	}
	return nil
}

// --- точные обращения

// notFound — ответ справки «такого нет», а не сбой.
type notFound struct {
	text string
	typ  bool // не найден сам тип
}

func (e *notFound) Error() string { return e.text }

type ambiguous struct{ text string }

func (e *ambiguous) Error() string { return e.text }

func single(name string, types []*item) (*item, error) {
	switch len(types) {
	case 0:
		return nil, &notFound{"**Тип не найден:** " + name, true}
	case 1:
		return types[0], nil
	}
	return nil, &ambiguous{"Уточните тип «" + name + "»: " + joinNames(types)}
}

func joinNames(items []*item) string {
	names := make([]string, len(items))
	for n, i := range items {
		names[n] = i.name
	}
	return strings.Join(names, ", ")
}

func (x *index) typ(name string) (*item, error)   { return single(name, x.names.candidates(name)) }
func (x *index) owner(name string) (*item, error) { return single(name, x.names.owners(name)) }

// global — глобальный метод или свойство по русскому или английскому имени.
func (x *index) global(name string, k kind) *item {
	if found := x.sorted[k].items[strings.ToLower(name)]; found != nil {
		return found
	}
	for _, i := range x.exactName(name, &k) {
		if i.owner == "" {
			return i
		}
	}
	return nil
}

func memberOf(t *item, name string) *item {
	for _, m := range t.members() {
		if strings.EqualFold(m.name, name) || strings.EqualFold(m.en, name) {
			return m
		}
	}
	return nil
}

// member ищет член типа. Если запись означает несколько типов, выбирает имя члена: НайтиПоКоду есть только у менеджера.
func (x *index) member(typeName, name string) (*item, error) {
	owners := x.names.owners(typeName)
	if len(owners) == 0 {
		return nil, &notFound{"**Тип не найден:** " + typeName, true}
	}
	var found, types []*item
	for _, t := range owners {
		if m := memberOf(t, name); m != nil {
			found, types = append(found, m), append(types, t)
		}
	}
	switch len(found) {
	case 0:
		return nil, &notFound{fmt.Sprintf("Элемент '%s' в типе '%s' не найден", name, typeName), false}
	case 1:
		return found[0], nil
	}
	return nil, &ambiguous{"Уточните тип «" + typeName + "»: " + joinNames(types)}
}

// shortMember различает «СправочникСсылка.Пустая» (метод) и «СправочникСсылка.Номенклатура» (тип с именем справочника):
// если у типа есть член с таким именем, имеется в виду он.
func (x *index) shortMember(name string) *item {
	dot := strings.LastIndex(name, ".")
	if dot < 0 || x.names.known(name) {
		return nil
	}
	found, _ := x.member(name[:dot], name[dot+1:])
	return found
}

// membersNamed — члены любых типов с точным именем, а если таких нет — значения перечислений.
func (x *index) membersNamed(name string) []*item {
	var found []*item
	for _, i := range x.exactName(name, nil) {
		if i.owner != "" {
			found = append(found, i)
		}
	}
	if len(found) == 0 {
		found = x.enumValues[strings.ToLower(trim(name))]
	}
	return found
}

// suggest — подсказка для имени, которого нет: члены типов с этим именем, затем похожие имена.
func (x *index) suggest(name string) []*item {
	members := x.membersNamed(name)
	found := append(append([]*item{}, members[:min(len(members), 5)]...), x.similar(name, nil)...)
	found = found[:min(len(found), 5)]
	dot := strings.LastIndex(name, ".")
	if len(found) > 0 || dot < 0 {
		return found
	}
	for _, t := range x.names.owners(name[:dot]) {
		if m := memberOf(t, name[dot+1:]); m != nil {
			found = append(found, m)
		}
	}
	if len(found) == 0 {
		found = x.similar(name[:strings.Index(name, ".")], nil)
	}
	return found
}

// inExtensions — члены типов-расширений с part в имени: ПодсказкаВвода описана не у ПолеФормы, а у «Расширение поля формы для поля ввода».
func (x *index) inExtensions(typeName, part string) []*item {
	part = strings.ToLower(trim(part))
	if part == "" {
		return nil
	}
	var exact, rest []*item
	for _, owner := range x.names.owners(typeName) {
		for _, t := range x.names.extensions(owner) {
			for _, list := range [][]*item{t.properties, t.methods, t.events} {
				for _, m := range list {
					name := strings.ToLower(m.name)
					if name == part {
						exact = append(exact, m)
					} else if strings.Contains(name, part) {
						rest = append(rest, m)
					}
				}
			}
		}
	}
	found := append(exact, rest...)
	return found[:min(len(found), 5)]
}

// suggestMembers — похожие члены типа: те же слова в другом порядке, часть имени, другое окончание; иначе члены других типов с этим именем.
func (x *index) suggestMembers(typeName, name string) []*item {
	owners := x.names.owners(typeName)
	words := nameWords(name)
	type scored struct {
		item  *item
		score float64
	}
	var near []scored
	for _, owner := range owners {
		for _, t := range append([]*item{owner}, x.names.extensions(owner)...) {
			for _, m := range t.members() {
				if s := similarity(words, nameWords(m.name)); s >= 0.5 {
					near = append(near, scored{m, s})
				}
			}
		}
	}
	sort.SliceStable(near, func(a, b int) bool { return near[a].score > near[b].score })
	if len(near) > 0 && near[0].score == 1 {
		return []*item{near[0].item}
	}
	query := []rune(strings.ToLower(name))
	stem := string(query[:min(len(query), max(4, len(query)*2/3))])
	var found []*item
	for _, owner := range owners {
		for _, m := range owner.members() {
			own := strings.ToLower(m.name)
			if strings.Contains(own, string(query)) || strings.Contains(string(query), own) || strings.HasPrefix(own, stem) {
				found = append(found, m)
			}
		}
	}
	if len(found) == 0 {
		seen := map[string]bool{}
		for _, n := range near {
			if !seen[n.item.name] {
				seen[n.item.name] = true
				found = append(found, n.item)
			}
		}
	}
	if len(found) == 0 { // «Справочники» + НайтиПоКоду: метод есть у менеджера одного справочника
		for _, t := range x.names.owners(typeName + ".Имя") {
			if m := memberOf(t, name); m != nil {
				found = append(found, m)
			}
		}
		for _, m := range x.membersNamed(name) {
			if !contains(found, m) {
				found = append(found, m)
			}
		}
	}
	return found[:min(len(found), 5)]
}

func contains(items []*item, wanted *item) bool {
	for _, i := range items {
		if i == wanted {
			return true
		}
	}
	return false
}
