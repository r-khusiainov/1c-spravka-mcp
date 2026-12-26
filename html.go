package main

import (
	"html"
	"slices"
	"strings"
	"unicode/utf8"
)

// Потоковый разбор HTML справки: события «открыт тег», «закрыт тег», «текст».
// Правила неявного закрытия тегов — как в браузере: <div> закрывает <p>, лишний </p> создаёт пустой абзац.
// Текст приходит частями: по строке исходника, отдельно каждая сущность (&lt;) — на это опирается разбор страниц.

type htmlHandler interface {
	openTag(name string, attributes map[string]string)
	closeTag(name string)
	text(s string)
}

var (
	voidTags = set("area", "base", "basefont", "br", "col", "command", "embed", "frame", "hr", "img", "input", "isindex", "keygen", "link", "meta", "param", "source", "track", "wbr")
	closesP  = set("p", "h1", "h2", "h3", "h4", "h5", "h6", "address", "article", "aside", "blockquote", "details", "div", "dl", "fieldset", "figcaption",
		"figure", "footer", "form", "header", "hr", "main", "nav", "ol", "pre", "section", "table", "ul")
	closes = map[string]map[string]bool{
		"tr": set("tr", "th", "td"), "th": set("th"), "td": set("thead", "th", "td"), "body": set("head", "link", "script"),
		"li": set("li"), "tbody": set("thead", "tbody"), "tfoot": set("thead", "tbody"), "dd": set("dt", "dd"), "dt": set("dt", "dd"),
	}
	onlyP = set("p")
)

func set(items ...string) map[string]bool {
	result := make(map[string]bool, len(items))
	for _, item := range items {
		result[item] = true
	}
	return result
}

type htmlParser struct {
	h     htmlHandler
	stack []string
}

func parseHTML(source string, h htmlHandler) {
	p := htmlParser{h: h}
	if !utf8.ValidString(source) {
		source = strings.ToValidUTF8(source, "\uFFFD")
	}
	for len(source) > 0 {
		at := strings.IndexByte(source, '<')
		if at < 0 {
			p.lines(source)
			return
		}
		if at+1 < len(source) && !isTagStart(source[at+1]) { // «<Имя справочника>» — текст, а не тег
			if at > 0 {
				p.lines(source[:at])
			}
			end := strings.IndexByte(source[at+1:], '<')
			if end < 0 {
				end = len(source) - at - 1
			}
			p.lines(source[at : at+1+end])
			source = source[at+1+end:]
			continue
		}
		p.lines(source[:at])
		source = p.tag(source[at:])
	}
}

func isTagStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '/' || c == '!' || c == '?'
}

func (p *htmlParser) lines(s string) {
	for len(s) > 0 {
		line := s
		if i := strings.IndexAny(s, "\r\n"); i >= 0 {
			line, s = s[:i], s[i+1:]
		} else {
			s = ""
		}
		p.line(line)
	}
}

func (p *htmlParser) line(s string) {
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			continue
		}
		end := strings.IndexByte(s[i:], ';')
		if end < 0 || end > 32 {
			continue
		}
		entity := s[i : i+end+1]
		value := html.UnescapeString(entity)
		if value == entity || strings.HasSuffix(value, ";") {
			continue
		}
		if i > start {
			p.h.text(s[start:i])
		}
		p.h.text(value)
		i += end
		start = i + 1
	}
	if start < len(s) {
		p.h.text(s[start:])
	}
}

// tag разбирает тег в начале s и возвращает остаток.
func (p *htmlParser) tag(s string) string {
	if strings.HasPrefix(s, "<!--") {
		if _, after, ok := strings.Cut(s, "-->"); ok {
			return after
		}
		return ""
	}
	if len(s) == 1 { // «<» в самом конце страницы
		return ""
	}
	if s[1] == '!' || s[1] == '?' {
		if _, after, ok := strings.Cut(s, ">"); ok {
			return after
		}
		return ""
	}
	closing := s[1] == '/'
	i := 1
	if closing {
		i = 2
	}
	start := i
	for i < len(s) && !strings.ContainsRune(" \t\r\n/>", rune(s[i])) {
		i++
	}
	name := strings.ToLower(s[start:i])
	if closing {
		end := strings.IndexByte(s[i:], '>')
		if end < 0 {
			return ""
		}
		p.close(name)
		return s[i+end+1:]
	}
	var attributes map[string]string
	for i < len(s) && s[i] != '>' {
		if strings.IndexByte(" \t\r\n/", s[i]) >= 0 {
			i++
			continue
		}
		start = i
		for i < len(s) && !strings.ContainsRune("= \t\r\n/>", rune(s[i])) {
			i++
		}
		key, value := strings.ToLower(s[start:i]), ""
		for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
			i++
		}
		if i < len(s) && s[i] == '=' {
			for i++; i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0; i++ {
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				end := strings.IndexByte(s[i+1:], s[i])
				if end < 0 {
					return ""
				}
				value = s[i+1 : i+1+end]
				i += end + 2
			} else {
				start = i
				for i < len(s) && !strings.ContainsRune(" \t\r\n>", rune(s[i])) {
					i++
				}
				value = s[start:i]
			}
		} else if i == start { // непонятный знак
			i++
			continue
		}
		if attributes == nil {
			attributes = map[string]string{}
		}
		if _, exists := attributes[key]; !exists {
			attributes[key] = html.UnescapeString(value)
		}
	}
	p.open(name, attributes)
	return s[min(i+1, len(s)):]
}

func (p *htmlParser) open(name string, attributes map[string]string) {
	closed := closes[name]
	if closesP[name] {
		closed = onlyP
	}
	for len(p.stack) > 0 && closed[p.stack[len(p.stack)-1]] {
		p.pop()
	}
	p.h.openTag(name, attributes)
	if voidTags[name] {
		p.h.closeTag(name)
	} else {
		p.stack = append(p.stack, name)
	}
}

func (p *htmlParser) pop() {
	last := len(p.stack) - 1
	name := p.stack[last]
	p.stack = p.stack[:last]
	p.h.closeTag(name)
}

func (p *htmlParser) close(name string) {
	if voidTags[name] {
		if name == "br" { // </br> браузер показывает как перевод строки
			p.h.openTag(name, nil)
			p.h.closeTag(name)
		}
		return
	}
	for i, v := range slices.Backward(p.stack) {
		if v == name {
			for len(p.stack) > i {
				p.pop()
			}
			return
		}
	}
	if name == "p" {
		p.h.openTag(name, nil)
		p.h.closeTag(name)
	}
}
