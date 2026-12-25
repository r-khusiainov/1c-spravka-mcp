package main

import (
	"errors"
	"strings"
)

const (
	maxNames  = 20
	smallType = 25
	// Предел ответа, знаков (меньше порога Claude Code в 10 тысяч токенов)
	lookupLimit = 24_000
	separator   = "\n\n---\n"
)

// lookup отдаёт карточки по списку имён. Каждое лишнее обращение агента стоит дороже самой карточки: клиент заново отправляет
// модели весь разговор. Поэтому вместо отказа ответ сразу содержит то, за чем агент пришёл бы следующим запросом:
// карточку похожего имени, члена из типа-расширения, замены устаревшего.
func (x *index) lookup(names []string, find string) string {
	var requested []string
	seen := map[string]bool{}
	for _, name := range names {
		name = trim(strings.TrimSuffix(strings.Trim(trim(name), "«»\"`"), "()"))
		if key := strings.ToLower(name); name != "" && !seen[key] {
			seen[key] = true
			requested = append(requested, name)
		}
	}
	skipped := append([]string{}, requested[min(len(requested), maxNames):]...)
	var shown []string
	size := 0
next:
	for _, name := range requested[:min(len(requested), maxNames)] {
		card := x.withLanguage(name, find)
		if size > 0 && size+length(card) > lookupLimit {
			skipped = append(skipped, name)
			continue
		}
		// Один и тот же ответ приходит по двум именам, если второе — замена первого
		kept := shown[:0:0]
		for _, s := range shown {
			if strings.Contains(s, card) {
				continue next
			}
			if !strings.Contains(card, s) {
				kept = append(kept, s)
			}
		}
		shown = append(kept, card)
		size += length(card)
	}
	if len(skipped) > 0 {
		shown = append(shown, "Не поместились, запросите отдельно: "+strings.Join(skipped, ", "))
	}
	return strings.Join(shown, separator)
}

func (x *index) cardByName(name, find string) string {
	const constructor = "новый "
	if strings.HasPrefix(strings.ToLower(name), constructor) {
		typeName, _, _ := strings.Cut(name[len(constructor):], "(")
		return x.constructorsByName(trim(typeName), find)
	}
	dot := strings.LastIndex(name, ".")
	if dot >= 0 && strings.Contains(name, "*") {
		return x.membersByPart(name[:dot], strings.Trim(name[dot+1:], "*"))
	}
	if card, err := x.element(name, find); err == nil {
		return card
	} else {
		return failure(err, nil)
	}
}

func failure(err error, near []*item) string { return "❌ " + err.Error() + suggestions(near) }

func isAmbiguous(err error) bool {
	var a *ambiguous
	return errors.As(err, &a)
}

func (x *index) element(name, find string) (string, error) {
	if i := x.shortMember(name); i != nil {
		return x.withReplacement(i, find) + remark(i), nil
	}
	var cards []string
	if i := x.global(name, aMethod); i != nil {
		cards = append(cards, x.withReplacement(i, find))
	}
	t, err := x.typ(name)
	if isAmbiguous(err) {
		return "", err
	}
	if t != nil {
		cards = append(cards, x.withReplacement(t, find))
	}
	if i := x.global(name, aProperty); i != nil {
		cards = append(cards, x.withReplacement(i, find))
	}
	if cards != nil {
		return strings.Join(cards, "\n\n"), nil
	}
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return x.unknown(name, find), nil
	}
	t, err = x.owner(name) // «Справочники.Номенклатура» — запись менеджера, а не член
	if isAmbiguous(err) {
		return "", err
	}
	if t != nil {
		return x.withReplacement(t, find), nil
	}
	return x.memberByName(name[:dot], name[dot+1:], find)
}

func (x *index) memberByName(typeName, name, find string) (string, error) {
	i, err := x.member(typeName, name)
	if err == nil {
		return x.withReplacement(i, find) + remark(i), nil
	}
	var missing *notFound
	if !errors.As(err, &missing) {
		return "", err
	}
	full := typeName + "." + name
	if missing.typ { // «ФоновыеЗаданияМенеджер.Выполнить»: тип назван неточно, но у похожего есть этот член
		types := x.similarTypes(typeName)
		for _, t := range types {
			if m, err := x.member(t.name, name); err == nil {
				return x.instead(full, m, find), nil
			}
		}
		if len(types) == 0 {
			if types = x.suggest(full); len(types) == 0 {
				types = x.suggest(name)
			}
		}
		return failure(err, types), nil
	}
	var near []*item
	for _, m := range x.inExtensions(typeName, name) {
		if strings.EqualFold(m.name, name) {
			near = append(near, m)
		}
	}
	exact := near != nil
	if !exact {
		near = x.suggestMembers(typeName, name)
	}
	switch {
	case exact || len(near) == 1:
		card := x.instead(full, near[0], find)
		var others []string
		seen := map[string]bool{}
		for _, m := range near[1:] {
			if m.owner != "" && !seen[m.owner] {
				seen[m.owner] = true
				others = append(others, m.owner)
			}
		}
		if others != nil {
			card += "\nЕсть также: " + strings.Join(others, "; ")
		}
		return card, nil
	case len(near) > 1:
		return failure(err, near), nil
	}
	// Весь состав небольшого типа: выбрать из него проще, чем угадывать имя второй раз
	if t, _ := x.owner(typeName); t != nil && len(t.members()) <= smallType {
		return failure(err, nil) + "\n" + typeMembers(t, "", nil), nil
	}
	return failure(err, nil), nil
}

func (x *index) unknown(name, find string) string {
	near := x.suggest(name)
	if len(near) == 0 {
		near = x.similarTypes(name)
	}
	if len(near) == 1 {
		return x.instead(name, near[0], find)
	}
	if len(near) == 0 {
		near = x.search(name, nil, 3)
	}
	return nothing(near)
}

func (x *index) similarTypes(name string) []*item {
	var types []*item
	for _, i := range append(x.suggest(name), x.search(name, only(aType), 3)...) {
		if i.kind == aType && !contains(types, i) {
			types = append(types, i)
		}
	}
	return types
}

func (x *index) constructorsByName(name, find string) string {
	t, err := x.typ(name)
	if isAmbiguous(err) {
		return failure(err, nil)
	}
	if t == nil {
		near := x.similarTypes(name)
		if len(near) != 1 {
			return failure(err, near)
		}
		return "«Новый " + name + "» в справке нет, похожее:\n" + x.constructorsByName(near[0].name, find)
	}
	card := x.constructorsCard(t, find)
	other := x.replacement(t)
	if other == nil || other.kind != aType {
		return card
	}
	return "⚠️ Тип " + t.name + " не рекомендуется использовать, замена — " + other.name + ".\n" + card + separator + replacementTitle(t, other) + x.card(other, "")
}

// replacementTitle предупреждает, если замена работает не везде, где работал устаревший элемент:
// у ЗаписьФайлаАрхива нет мобильного клиента, который есть у ЗаписьZipФайла.
func replacementTitle(old, other *item) string {
	now := contexts(other.status.availability)
	if now == "" {
		return "Замена:\n"
	}
	have := set(strings.Split(now, ", ")...)
	var lost []string
	for _, place := range strings.Split(contexts(old.status.availability), ", ") {
		if place != "" && !have[place] {
			lost = append(lost, place)
		}
	}
	if lost == nil {
		return "Замена:\n"
	}
	return "Замена (⚠️ по справке недоступна там, где работал прежний элемент: " + strings.Join(lost, ", ") + "):\n"
}

func (x *index) membersByPart(typeName, part string) string {
	t, err := x.owner(typeName)
	if isAmbiguous(err) {
		return failure(err, nil)
	}
	if t == nil {
		return failure(err, x.similarTypes(typeName))
	}
	return typeMembers(t, part, x.inExtensions(typeName, part))
}

func (x *index) instead(name string, i *item, find string) string {
	// Имя верное, но описано у другого типа: ПодсказкаВвода есть у расширения поля формы, а не у ПолеФормы
	if strings.EqualFold(name[strings.LastIndex(name, ".")+1:], i.name) {
		return "«" + name + "» описано здесь:\n" + x.withReplacement(i, find)
	}
	return "«" + name + "» в справке нет, похожее:\n" + x.withReplacement(i, find)
}

// withReplacement — карточка, а у устаревшего элемента — ещё и карточка замены.
func (x *index) withReplacement(i *item, find string) string {
	card := x.card(i, find)
	if trim(find) != "" {
		return card
	}
	if other := x.replacement(i); other != nil {
		card += separator + replacementTitle(i, other) + x.card(other, "")
	}
	return card
}

func (x *index) replacement(i *item) *item {
	if len(i.status.replacements) != 1 {
		return nil
	}
	name := i.status.replacements[0]
	// Асинхронный вариант отличается от обычного только ожиданием результата, его имя уже есть в карточке
	if strings.EqualFold(name, i.name+"Асинх") {
		return nil
	}
	if dot := strings.LastIndex(name, "."); dot >= 0 { // «ОбработкаОшибок.ПодробноеПредставлениеОшибки» вместо глобального метода
		found, _ := x.member(name[:dot], name[dot+1:])
		return found
	}
	if i.owner == "" {
		if i.kind == aType {
			found, _ := x.typ(name)
			return found
		}
		return x.global(name, i.kind)
	}
	if found, _ := x.member(i.owner, name); found != nil && found != i {
		return found
	}
	// Член переехал вместе с типом: ЗаписьZipФайла → ЗаписьФайлаАрхива
	if owner, _ := x.owner(i.owner); owner != nil && len(owner.status.replacements) == 1 {
		found, _ := x.member(owner.status.replacements[0], name)
		return found
	}
	return nil
}

// remark — важное о платформе, чего нет в самой справке; источник назван в тексте.
func remark(i *item) string {
	if i.name != "ПередНачаломРаботыСистемы" || !strings.HasPrefix(i.owner, globalContext) {
		return ""
	}
	return "\n\n### Диалоги до открытия главного окна\n\n" +
		"По данным ИТС на момент публикации статьи, в этом обработчике нельзя дождаться ответа в немодальном диалоге до открытия главного окна управляемого приложения.\n\n" +
		"[Разработка конфигураций в режиме без использования модальности](https://its.1c.ru/docs/v8nonmodal/)"
}
