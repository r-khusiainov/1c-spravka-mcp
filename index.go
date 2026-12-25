package main

import (
	"math"
	"sort"
	"strings"
	"sync"
)

// index — поиск по именам (русским, английским, с опечатками) и по словам описаний.
type index struct {
	*model
	names    *typeNames
	language *language // язык запросов и операторы встроенного языка

	items      []*item // всё, кроме значений перечислений
	byName     map[string][]*item
	enumValues map[string][]*item
	postings   map[string][]posting
	sorted     map[kind]*prefixIndex
	enums      map[string][]*item // тип → значения

	wordsOnce sync.Once
	words     [][]string // слова имён типов и глобальных элементов, по items
}

type posting struct {
	id     int
	weight float32
}

type prefixIndex struct {
	keys  []string
	items map[string]*item
}

func newPrefixIndex(items []*item) *prefixIndex {
	p := &prefixIndex{items: map[string]*item{}}
	for _, i := range items {
		key := strings.ToLower(i.name)
		if p.items[key] == nil {
			p.keys = append(p.keys, key)
		}
		p.items[key] = i
	}
	sort.Strings(p.keys)
	return p
}

func (p *prefixIndex) find(prefix string) []*item {
	var found []*item
	for i := sort.SearchStrings(p.keys, prefix); i < len(p.keys) && strings.HasPrefix(p.keys[i], prefix); i++ {
		found = append(found, p.items[p.keys[i]])
	}
	return found
}

func newIndex(m *model) *index {
	x := &index{model: m, names: newTypeNames(m), byName: map[string][]*item{}, enumValues: map[string][]*item{}, postings: map[string][]posting{}, enums: map[string][]*item{}}
	x.sorted = map[kind]*prefixIndex{aMethod: newPrefixIndex(m.methods), aProperty: newPrefixIndex(m.properties), aType: newPrefixIndex(m.types)}
	x.items = append(append(x.items, m.methods...), m.properties...)
	for _, t := range m.types {
		x.items = append(x.items, t)
		if t.enum {
			x.enums[t.name] = t.properties
			for _, v := range t.properties {
				ru, en := strings.ToLower(v.name), strings.ToLower(v.en)
				x.enumValues[ru] = append(x.enumValues[ru], v)
				if en != "" && en != ru {
					x.enumValues[en] = append(x.enumValues[en], v)
				}
			}
		}
		if t.name != globalContext {
			x.items = append(x.items, t.methods...)
			if !t.enum {
				x.items = append(x.items, t.properties...)
			}
		}
		x.items = append(x.items, t.events...)
	}
	for id, i := range x.items {
		short, _, _ := strings.Cut(i.name, ".<")
		keys := []string{strings.ToLower(i.name), strings.ToLower(i.en), strings.ToLower(short)}
		for n, key := range keys {
			if key != "" && (n < 1 || keys[0] != key) && (n < 2 || keys[1] != key) {
				x.byName[key] = append(x.byName[key], i)
			}
		}
		scores := map[string]float32{}
		for _, w := range stems(first(firstLine(i.description), 300)) {
			scores[w] = 1
		}
		for _, w := range stems(i.owner) {
			scores[w] = max(scores[w], 1.5)
		}
		own := stems(i.name)
		for _, w := range own { // короткое имя, полностью покрытое запросом, ценнее длинного
			scores[w] = 2 + 2/float32(len(own))
		}
		for w, score := range scores {
			x.postings[w] = append(x.postings[w], posting{id, score})
		}
	}
	return x
}

// exactName — элементы с точным именем: сначала глобальные, затем члены частых типов.
func (x *index) exactName(name string, only *kind) []*item {
	var found []*item
	for _, i := range x.byName[strings.ToLower(trim(name))] {
		if i.is(only) {
			found = append(found, i)
		}
	}
	rank := func(i *item) [3]int {
		r := [3]int{0, 0, popularity(i)}
		if i.owner != "" {
			r[0] = 1
		}
		if i.thickOnly() {
			r[1] = 1
		}
		return r
	}
	sort.SliceStable(found, func(a, b int) bool {
		p, q := rank(found[a]), rank(found[b])
		for n := range p {
			if p[n] != q[n] {
				return p[n] < q[n]
			}
		}
		return false
	})
	return found
}

func (i *item) is(only *kind) bool { return only == nil || i.kind == *only }

var commonOwners = []string{"Запрос", "ТаблицаЗначений", "Массив", "Структура", "Соответствие", "СписокЗначений", "ДокументОбъект", "СправочникОбъект",
	"ДокументСсылка", "СправочникСсылка", "ФормаКлиентскогоПриложения", "ТаблицаФормы"}

func popularity(i *item) int {
	if i.owner == "" {
		return -1
	}
	short, _, _ := strings.Cut(i.owner, ".<")
	for n, name := range commonOwners {
		if name == short {
			return n
		}
	}
	return len(commonOwners)
}

// Сокращения, которых в справке нет: там только полная запись.
var abbreviations = map[string]string{"jwt": "JSON Web Token"}

// text ищет по словам имени и описания: нужна хотя бы половина слов запроса, а для одного СоставногоИмени — все.
func (x *index) text(query string, only *kind) []*item {
	query = trim(query)
	source := query
	if full := abbreviations[strings.ToLower(query)]; full != "" {
		source = full
	}
	words := stems(source)
	if len(words) == 0 {
		return nil
	}
	score, hits := map[int]float32{}, map[int]int{}
	for _, w := range words {
		list := x.postings[w]
		if len(list) == 0 {
			continue
		}
		idf := float32(math.Log(float64(1 + float32(len(x.items))/float32(len(list)))))
		for _, p := range list {
			score[p.id] += idf * p.weight
			hits[p.id]++
		}
	}
	required := (len(words) + 1) / 2
	if !strings.ContainsAny(query, " \t\r\n\u00a0") {
		required = len(words)
	}
	type scored struct {
		id    int
		value float32
	}
	var found []scored
	for id, value := range score {
		i := x.items[id]
		if hits[id] < required || !i.is(only) {
			continue
		}
		coverage := float32(hits[id]) / float32(len(words))
		value = value * coverage * coverage
		if i.thickOnly() || i.deprecated() {
			value *= 0.6
		}
		if containsAll(stems(i.name), words) { // ОткрытьФорму для запроса «открыть форму» важнее, чем Форма.Открыть
			value *= 1.6
		}
		found = append(found, scored{id, value})
	}
	sort.Slice(found, func(a, b int) bool {
		if found[a].value != found[b].value {
			return found[a].value > found[b].value
		}
		p, q := x.items[found[a].id], x.items[found[b].id]
		if x, y := popularity(p), popularity(q); x != y {
			return x < y
		}
		if p.name != q.name {
			return p.name < q.name
		}
		return found[a].id < found[b].id
	})
	result := make([]*item, 0, min(len(found), 50))
	for _, f := range found[:min(len(found), 50)] {
		result = append(result, x.items[f.id])
	}
	return result
}

func containsAll(all, part []string) bool {
	have := set(all...)
	for _, w := range part {
		if !have[w] {
			return false
		}
	}
	return true
}

func (x *index) known(name string) bool {
	key := strings.ToLower(trim(name))
	return x.byName[key] != nil || x.enumValues[key] != nil || len(x.names.candidates(name)) > 0
}

// similar — имена на расстоянии одной-двух правок, а если таких нет — из тех же слов.
func (x *index) similar(name string, only *kind) []*item {
	key := []rune(strings.ToLower(trim(name)))
	if len(key) < 4 {
		return nil
	}
	limit := 2
	if len(key) < 7 {
		limit = 1
	}
	type near struct {
		name     string
		distance int
	}
	var names []near
	for candidate := range x.byName {
		runes := len([]rune(candidate))
		if runes-len(key) > limit || len(key)-runes > limit {
			continue
		}
		if d := distance(key, []rune(candidate), limit); d <= limit {
			names = append(names, near{candidate, d})
		}
	}
	sort.Slice(names, func(a, b int) bool {
		if names[a].distance != names[b].distance {
			return names[a].distance < names[b].distance
		}
		return names[a].name < names[b].name
	})
	var found []*item
	seen := map[[2]string]bool{}
	for _, n := range names {
		exact := x.exactName(n.name, only)
		for _, i := range exact[:min(len(exact), 2)] {
			if id := [2]string{i.owner, i.name}; !seen[id] {
				seen[id] = true
				found = append(found, i)
			}
		}
	}
	if len(found) == 0 {
		found = x.sameWords(name, only)
	}
	return found[:min(len(found), 5)]
}

func (x *index) sameWords(name string, only *kind) []*item {
	query := nameWords(name)
	if len(query) < 2 {
		return nil
	}
	x.wordsOnce.Do(func() {
		x.words = make([][]string, len(x.items))
		for id, i := range x.items {
			if i.owner == "" {
				x.words[id] = nameWords(i.name)
			}
		}
	})
	var found []*item
	for id, words := range x.words {
		if words != nil && x.items[id].is(only) && similarity(query, words) == 1 {
			found = append(found, x.items[id])
		}
	}
	return found
}

// distance — расстояние Дамерау — Левенштейна; больше limit не уточняется.
func distance(a, b []rune, limit int) int {
	before, previous := make([]int, len(b)+1), make([]int, len(b)+1)
	for i := range previous {
		previous[i] = i
	}
	for i := 1; i <= len(a); i++ {
		current := make([]int, len(b)+1)
		current[0] = i
		best := i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			value := min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				value = min(value, before[j-2]+1)
			}
			current[j] = value
			best = min(best, value)
		}
		if best > limit {
			return limit + 1
		}
		before, previous = previous, current
	}
	return previous[len(b)]
}

var stopWords = set("в", "во", "и", "или", "на", "по", "из", "с", "со", "к", "ко", "от", "до", "для", "о", "об", "у", "за", "при", "как", "не", "что", "это",
	"the", "a", "of", "in", "to", "for")

var endings = strings.Fields(`иями ями ами ого его ому ему ыми ими ться ость ости ение ения ании ание ания ать ять ить еть ует ает яет ый ий ой ая яя ое ее ые ие
	ых их ым им ом ем ов ев ей ах ях ую юю ию ия ии ка ки ку ке а я о е ы и у ю ь й`)

// stems — основы слов текста без повторов, в порядке появления.
func stems(text string) []string {
	var result []string
	seen := map[string]bool{}
	for _, w := range camelWords(text) {
		w = strings.ReplaceAll(strings.ToLower(w), "ё", "е")
		if stopWords[w] {
			continue
		}
		size := len([]rune(w))
		for _, ending := range endings {
			if strings.HasSuffix(w, ending) && size-len([]rune(ending)) >= 4 {
				w = strings.TrimSuffix(w, ending)
				break
			}
		}
		if !seen[w] {
			seen[w] = true
			result = append(result, w)
		}
	}
	return result
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func first(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	count := 0
	for i := range s {
		if count == limit {
			return s[:i]
		}
		count++
	}
	return s
}
