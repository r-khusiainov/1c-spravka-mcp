package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Файл справки (*.hbk) — контейнер 1С. Внутри нужны две записи:
// PackBlock — сжатое оглавление, FileStorage — ZIP со страницами HTML.

type hbk struct {
	root  []*page
	files map[string]*zip.File
}

// page — страница оглавления. first и second — заголовки в порядке файла: у разделов справки второй бывает пустым.
type page struct {
	ru, title string // title — имя раздела («Свойства», «Методы»), ru — имя элемента
	path      string
	children  []*page
}

func openHbk(path string) (result *hbk, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil { // обрезанный файл: чтение за границей
			err = fmt.Errorf("файл справки %s повреждён или не поддерживается: %v", path, r)
		}
	}()
	bodies := entities(data)
	pack, storage := bodies["PackBlock"], bodies["FileStorage"]
	if pack == nil || storage == nil {
		return nil, fmt.Errorf("в файле %s нет оглавления или страниц справки", path)
	}
	toc, err := inflateFirst(pack)
	if err != nil {
		return nil, fmt.Errorf("оглавление справки: %w", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(storage), int64(len(storage)))
	if err != nil {
		return nil, fmt.Errorf("страницы справки: %w", err)
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, f := range archive.File {
		files[f.Name] = f
	}
	root, err := parseToc(string(toc))
	if err != nil {
		return nil, fmt.Errorf("оглавление справки: %w", err)
	}
	return &hbk{root, files}, nil
}

func entities(data []byte) map[string][]byte {
	// Блок: перевод строки, три шестнадцатеричных числа (размер данных, размер блока, следующий блок), перевод строки
	size := func(at int) int {
		n, err := strconv.ParseInt(string(data[at:at+8]), 16, 64)
		if err != nil {
			panic(err)
		}
		return int(n)
	}
	const header = 16
	payload := size(header + 2)
	table := data[header+2+9+9+11:][:payload]
	result := map[string][]byte{}
	for ; len(table) >= 12; table = table[12:] {
		head, body := int(binary.LittleEndian.Uint32(table)), int(binary.LittleEndian.Uint32(table[4:]))
		if binary.LittleEndian.Uint32(table[8:]) != math.MaxInt32 {
			panic("неизвестная структура контейнера")
		}
		raw := data[head+2+9+40:][:size(head+2)-24]
		units := make([]uint16, len(raw)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(raw[2*i:])
		}
		if body == math.MaxInt32 { // запись без содержимого: IndexMainData в справке языка запросов
			continue
		}
		result[string(utf16.Decode(units))] = chain(data, body, size)
	}
	return result
}

// chain собирает запись из цепочки блоков: небольшая справка хранит в них оглавление по частям.
func chain(data []byte, at int, size func(int) int) []byte {
	rest := size(at + 2)
	var result []byte
	for {
		n := min(size(at+2+9), rest)
		part := data[at+2+9+20:][:n]
		next := size(at + 2 + 9 + 9)
		if result == nil && n == rest {
			return part
		}
		if n == 0 { // иначе блок, который ссылается на себя, читался бы бесконечно
			panic("пустой блок в цепочке")
		}
		result = append(result, part...)
		if rest -= n; rest <= 0 || next == math.MaxInt32 {
			return result
		}
		at = next
	}
}

// inflateFirst распаковывает первый файл ZIP по его локальному заголовку.
func inflateFirst(data []byte) ([]byte, error) {
	if len(data) < 30 || string(data[:4]) != "PK\x03\x04" {
		return nil, errors.New("ожидался архив ZIP")
	}
	start := 30 + int(binary.LittleEndian.Uint16(data[26:])) + int(binary.LittleEndian.Uint16(data[28:]))
	if binary.LittleEndian.Uint16(data[8:]) == 0 {
		return data[start:][:binary.LittleEndian.Uint32(data[18:])], nil
	}
	return io.ReadAll(flate.NewReader(bytes.NewReader(data[start:])))
}

// parseToc разбирает оглавление {число,{id,родитель,число,дети…,{n,n,{n,n,{"язык","имя"},{"язык","имя"}},"путь"}},…}.
func parseToc(text string) ([]*page, error) {
	tokens := tokenize(text)
	pos := 0
	next := func() string {
		if pos >= len(tokens) {
			panic("неожиданный конец")
		}
		pos++
		return tokens[pos-1]
	}
	expect := func(want string) {
		if got := next(); got != want {
			panic(fmt.Sprintf("ожидалось %q, получено %q", want, got))
		}
	}
	number := func() int {
		n, err := strconv.Atoi(next())
		if err != nil {
			panic(err)
		}
		return n
	}
	str := func() string {
		s := next()
		if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
			panic("ожидалась строка, получено " + s)
		}
		return strings.ReplaceAll(s[1:len(s)-1], `"`, "")
	}
	top := &page{}
	byID := map[int]*page{0: top}
	expect("{")
	number()
	for pos < len(tokens) && tokens[pos] != "}" {
		expect("{")
		id, parent, count := number(), number(), number()
		for range count {
			number()
		}
		expect("{")
		number()
		number()
		expect("{")
		number()
		number()
		var names []string
		for len(names) < 2 && tokens[pos] != "}" {
			expect("{")
			str()
			names = append(names, str())
			expect("}")
		}
		expect("}")
		p := &page{path: str()}
		expect("}")
		expect("}")
		switch len(names) {
		case 1:
			p.title = names[0]
		case 2:
			p.ru, p.title = names[0], names[1]
		}
		byID[id] = p
		if owner := byID[parent]; owner != nil {
			owner.children = append(owner.children, p)
		}
	}
	return top.children, nil
}

func tokenize(text string) []string {
	var tokens []string
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case strings.HasPrefix(text[i:], "\uFEFF"):
			i += len("\uFEFF")
		case c == ',' || c < 0x80 && unicode.IsSpace(rune(c)):
			i++
		case c == '{' || c == '}':
			tokens = append(tokens, text[i:i+1])
			i++
		case c == '"':
			end := i + 1
			for end < len(text) && (text[end] != '"' || end+1 < len(text) && text[end+1] == '"') {
				if text[end] == '"' {
					end++
				}
				end++
			}
			end = min(end+1, len(text))
			tokens = append(tokens, text[i:end])
			i = end
		default:
			end := i
			for end < len(text) && !strings.ContainsRune("{},\" \t\r\n", rune(text[end])) {
				end++
			}
			tokens = append(tokens, text[i:end])
			i = end
		}
	}
	return tokens
}
