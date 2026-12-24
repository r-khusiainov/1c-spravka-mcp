package main

import (
	"regexp"
	"strings"
)

// typeNames находит тип по записи из кода: «ДокументОбъект.ЗаказКлиента», «Справочники.Номенклатура», «ФоновыеЗадания», «ManagedForm».
type typeNames struct {
	types         []*item
	exact         map[string][]*item
	aliases       map[string][]*item
	propertyTypes map[string]string
	kinds         map[string][]*item // «Справочники», «Справочник», «Catalogs» → типы, которые за ними стоят
}

const extensionOf = "Расширение поля формы для "

var extended = map[string]string{
	"ПолеФормы": extensionOf, "ТаблицаФормы": "Расширение таблицы формы для ", "ГруппаФормы": "Расширение группы формы для ",
	"ДекорацияФормы": "Расширение декорации формы для ", "ДополнениеЭлементаФормы": "Расширение дополнения элемента формы для ",
	"ФормаКлиентскогоПриложения": "Расширение формы клиентского приложения для ",
}

// Глобальное свойство → начало имени типа менеджера одного объекта.
var managers = [][2]string{
	{"Справочники", "Справочник"}, {"Документы", "Документ"}, {"Перечисления", "Перечисление"}, {"Константы", "Константа"},
	{"ЖурналыДокументов", "ЖурналДокументов"}, {"Отчеты", "Отчет"}, {"Обработки", "Обработка"},
	{"ПланыВидовХарактеристик", "ПланВидовХарактеристик"}, {"ПланыСчетов", "ПланСчетов"}, {"ПланыВидовРасчета", "ПланВидовРасчета"},
	{"ПланыОбмена", "ПланОбмена"}, {"РегистрыСведений", "РегистрСведений"}, {"РегистрыНакопления", "РегистрНакопления"},
	{"РегистрыБухгалтерии", "РегистрБухгалтерии"}, {"РегистрыРасчета", "РегистрРасчета"}, {"БизнесПроцессы", "БизнесПроцесс"},
	{"Задачи", "Задача"}, {"Последовательности", "Последовательность"}, {"КритерииОтбора", "КритерийОтбора"},
	{"ХранилищаНастроек", "ХранилищеНастроек"},
}

var tabularOwners = []string{
	"", "БизнесПроцесс", "ВнешнийОтчет", "ВнешняяОбработка", "Документ", "Задача", "Обработка", "Отчет", "ПланВидовРасчета",
	"ПланВидовХарактеристик", "ПланОбмена", "ПланСчетов", "Справочник",
}

const (
	tabularPart = "Табличная часть"
	tabularRow  = "Строка табличной части"
)

func newTypeNames(m *model) *typeNames {
	n := &typeNames{types: m.types, exact: map[string][]*item{}, aliases: map[string][]*item{}, propertyTypes: map[string]string{}, kinds: map[string][]*item{}}
	english := map[string]string{}
	for _, p := range m.properties {
		for _, name := range []string{p.name, p.en} {
			if name != "" {
				n.propertyTypes[strings.ToLower(name)] = p.valueType
			}
		}
		if key := strings.ToLower(p.name); english[key] == "" {
			english[key] = p.en
		}
	}
	for _, t := range m.types {
		key := strings.ToLower(t.name)
		n.exact[key] = append(n.exact[key], t)
	}
	for _, t := range m.types {
		if short, _, found := strings.Cut(t.name, ".<"); found {
			n.alias(short, t)
		}
		if t.en != "" {
			short, _, _ := strings.Cut(t.en, ".<")
			n.alias(short, t)
		}
		suffix := ""
		switch {
		case strings.EqualFold(t.name, tabularPart):
			suffix = "ТабличнаяЧасть"
		case strings.EqualFold(t.name, tabularRow):
			suffix = "ТабличнаяЧастьСтрока"
		default:
			continue
		}
		for _, prefix := range tabularOwners {
			n.alias(prefix+suffix, t)
		}
	}
	// Прежнее имя типа, которое осталось в старом коде и в памяти моделей
	for _, t := range n.candidates("ФормаКлиентскогоПриложения") {
		n.alias("УправляемаяФорма", t)
		n.alias("ManagedForm", t)
	}
	for _, pair := range managers {
		collection, kind := pair[0], pair[1]
		manager := n.candidates(kind + "Менеджер")
		n.kinds[strings.ToLower(collection)] = manager
		n.kinds[strings.ToLower(english[strings.ToLower(collection)])] = manager
		// «Справочник.Номенклатура» не говорит, нужен менеджер, объект или ссылка: решает имя члена
		var all []*item
		for _, suffix := range []string{"Менеджер", "Объект", "Ссылка"} {
			all = append(all, n.candidates(kind+suffix)...)
		}
		n.kinds[strings.ToLower(kind)] = all
		if len(manager) > 0 {
			short, _, _ := strings.Cut(manager[0].en, ".<")
			n.kinds[strings.ToLower(strings.TrimSuffix(short, "Manager"))] = all
		}
	}
	delete(n.kinds, "")
	return n
}

func (n *typeNames) alias(name string, t *item) {
	key := strings.ToLower(name)
	for _, other := range n.aliases[key] {
		if other == t {
			return
		}
	}
	n.aliases[key] = append(n.aliases[key], t)
}

// extensions — типы, где описаны члены, зависящие от вида элемента. Первым идёт поле ввода: оно нужно чаще всего.
func (n *typeNames) extensions(t *item) []*item {
	prefix := extended[t.name]
	if prefix == "" {
		return nil
	}
	var first, rest []*item
	for _, other := range n.types {
		if !strings.HasPrefix(other.name, prefix) {
			continue
		}
		if strings.HasSuffix(other.name, " для поля ввода") {
			first = append(first, other)
		} else {
			rest = append(rest, other)
		}
	}
	return append(first, rest...)
}

// known — имя типа записано точно, без имени объекта конфигурации.
func (n *typeNames) known(name string) bool {
	key := strings.ToLower(name)
	return n.exact[key] != nil || n.aliases[key] != nil
}

func (n *typeNames) candidates(name string) []*item {
	key := strings.ToLower(name)
	if found := n.exact[key]; found != nil {
		return found
	}
	if found := n.aliases[key]; found != nil {
		return found
	}
	return n.concrete(name)
}

// owners — типы, у которых искать член; «Справочник.Номенклатура» даёт менеджер, объект и ссылку.
func (n *typeNames) owners(name string) []*item {
	if found := n.candidates(name); len(found) > 0 {
		return found
	}
	var found []*item
	if types := n.propertyTypes[strings.ToLower(name)]; types != "" {
		for _, t := range strings.Split(types, ",") {
			found = append(found, n.candidates(trim(t))...)
		}
	}
	if len(found) > 0 {
		return found
	}
	kind, object, ok := strings.Cut(name, ".")
	if !ok || trim(object) == "" || strings.ContainsAny(object, ".") || strings.Contains(name, " ") {
		return nil
	}
	return n.kinds[strings.ToLower(kind)]
}

// concrete — имя с объектом конфигурации: «ДокументОбъект.ЗаказКлиента» → «ДокументОбъект.<Имя документа>».
func (n *typeNames) concrete(name string) []*item {
	parts := strings.Split(name, ".")
	if len(parts) < 2 || strings.ContainsAny(name, " \t\r\n") {
		return nil
	}
	for _, part := range parts {
		if part == "" {
			return nil
		}
	}
	var found []*item
	for _, t := range n.aliases[strings.ToLower(parts[0])] {
		parameters := strings.Count(t.name, ".<")
		if parameters > 0 && parameters == len(parts)-1 ||
			len(parts) == 3 && (strings.EqualFold(t.name, tabularPart) || strings.EqualFold(t.name, tabularRow)) {
			found = append(found, t)
		}
	}
	return found
}

// --- слова составного имени

var wordEnd = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// camelWords делит «HTTPСоединениеСЛогом» на слова: граница — перед заглавной после строчной и на стыке латиницы с кириллицей у заглавных.
func camelWords(name string) []string {
	var words []string
	for _, part := range wordEnd.Split(name, -1) {
		runes := []rune(part)
		start := 0
		for i := 1; i < len(runes); i++ {
			a, b := runes[i-1], runes[i]
			if (isLower(a) || a >= '0' && a <= '9') && isUpper(b) || isLatinUpper(a) && isCyrillicUpper(b) || isCyrillicUpper(a) && isLatinUpper(b) {
				words = append(words, string(runes[start:i]))
				start = i
			}
		}
		if start < len(runes) {
			words = append(words, string(runes[start:]))
		}
	}
	return words
}

func isLatinUpper(r rune) bool    { return r >= 'A' && r <= 'Z' }
func isCyrillicUpper(r rune) bool { return r >= 'А' && r <= 'Я' || r == 'Ё' }
func isUpper(r rune) bool         { return isLatinUpper(r) || isCyrillicUpper(r) }
func isLower(r rune) bool         { return r >= 'a' && r <= 'z' || r >= 'а' && r <= 'я' || r == 'ё' }

var serviceWords = set("по", "при", "для", "из", "в", "на", "как", "с", "к", "и", "о", "об")

func nameWords(name string) []string {
	var words []string
	for _, w := range camelWords(name) {
		if w = strings.ToLower(w); !serviceWords[w] {
			words = append(words, w)
		}
	}
	return words
}

// similarity — доля совпавших слов без учёта порядка и падежа; 1 — имена состоят из одних и тех же слов.
func similarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	taken := make([]bool, len(b))
	common := 0
	for _, x := range a {
		for i, y := range b {
			if !taken[i] && sameWord(x, y) {
				taken[i] = true
				common++
				break
			}
		}
	}
	return float64(common) / float64(max(len(a), len(b)))
}

func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	const prefix = 4
	if min(len(x), len(y)) < prefix || max(len(x), len(y)) == prefix {
		return false
	}
	common := 0
	for common < min(len(x), len(y)) && x[common] == y[common] {
		common++
	}
	return common >= max(prefix, min(len(x), len(y))*2/3)
}
