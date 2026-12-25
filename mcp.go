package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Протокол MCP: JSON-RPC по стандартному вводу-выводу или по HTTP (Streamable HTTP без сессий).

//go:embed tools.json
var toolsJSON []byte

const instructions = "Справка платформы 1С:Предприятие (синтакс-помощник): API платформы, язык запросов, операторы встроенного языка."

// hints — подробные правила для Claude, включаются параметром --hints. По умолчанию выключены:
// ChatGPT повторяет этот текст в описании каждого инструмента.
//
//go:embed hints.txt
var hints string

// Версии протокола, которые клиент может запросить; на незнакомую сервер предлагает последнюю.
var protocols = []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// handle отвечает на одно сообщение; nil — уведомление, отвечать не нужно.
func (b *book) handle(message []byte) *response {
	var r request
	if err := json.Unmarshal(message, &r); err != nil {
		return &response{"2.0", json.RawMessage("null"), nil, &rpcError{-32700, "Сообщение — не объект JSON-RPC"}}
	}
	if r.ID == nil {
		return nil
	}
	answer := &response{Version: "2.0", ID: r.ID}
	switch r.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(r.Params, &p)
		version := protocols[len(protocols)-1]
		for _, known := range protocols {
			if known == p.ProtocolVersion {
				version = known
			}
		}
		answer.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "1c-spravka", "version": programVersion},
			"instructions":    b.instructions(),
		}
	case "ping":
		answer.Result = map[string]any{}
	case "tools/list":
		answer.Result = map[string]any{"tools": json.RawMessage(toolsJSON)}
	case "tools/call":
		if b.remote != nil {
			answer.Result = b.remote.call(r.Params)
			break
		}
		var p struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(r.Params, &p); err != nil {
			answer.Error = &rpcError{-32602, "Неверные параметры вызова: " + err.Error()}
			break
		}
		started := time.Now()
		text, err := b.call(p.Name, p.Arguments)
		if errors.Is(err, errUnknownTool) {
			answer.Error = &rpcError{-32602, "Нет инструмента " + p.Name}
			break
		}
		if err != nil {
			text = "❌ **Неверный запрос:** " + err.Error()
		}
		arguments, _ := json.Marshal(p.Arguments)
		mark := ""
		if strings.HasPrefix(text, "❌") {
			mark = ", не найдено"
		}
		log.Printf("%s %s: %d мс, %d зн.%s", p.Name, arguments, time.Since(started).Milliseconds(), length(text), mark)
		answer.Result = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil}
	default:
		answer.Error = &rpcError{-32601, "Метод не поддерживается: " + r.Method}
	}
	return answer
}

func (b *book) instructions() string {
	if b.hints {
		return trim(hints)
	}
	return instructions
}

var errUnknownTool = errors.New("нет инструмента")

// arguments разбирает параметры вызова и помнит, какие из них известны.
type arguments struct {
	raw   map[string]json.RawMessage
	known []string
	err   error
}

func (a *arguments) get(name string, to any) bool {
	a.known = append(a.known, name)
	raw := a.raw[name]
	if raw == nil || string(raw) == "null" {
		return false
	}
	if err := json.Unmarshal(raw, to); err != nil && a.err == nil {
		a.err = fmt.Errorf("параметр %s — неверное значение %s", name, first(string(raw), 100))
	}
	return true
}

// remark называет параметры, которых у инструмента нет: молча отброшенный параметр вводит агента в заблуждение.
func (a *arguments) remark() string {
	known := set(a.known...)
	var extra []string
	for name := range a.raw {
		if !known[name] {
			extra = append(extra, name)
		}
	}
	if extra == nil {
		return ""
	}
	sort.Strings(extra)
	return "\n⚠️ Неизвестные параметры не учтены: " + strings.Join(extra, ", ") + ". Есть: " + strings.Join(a.known, ", ") + "."
}

func (b *book) call(tool string, raw map[string]json.RawMessage) (string, error) {
	a := &arguments{raw: raw}
	switch tool {
	case "lookup":
		var names []string
		var find string
		var one string
		if json.Unmarshal(raw["names"], &one) == nil && one != "" { // одно имя строкой вместо списка
			names, a.known = []string{one}, []string{"names"}
		} else if !a.get("names", &names) {
			return "", errors.New("не указан обязательный параметр names")
		}
		a.get("find", &find)
		if a.err != nil {
			return "", a.err
		}
		if trim(strings.Join(names, "")) == "" {
			return "", errors.New("names — список имён, получен пустой")
		}
		x, err := b.index()
		if err != nil {
			return "", err
		}
		return x.lookup(names, find) + a.remark(), nil
	case "search":
		var query, typeName string
		limit := 5
		if !a.get("query", &query) {
			return "", errors.New("не указан обязательный параметр query")
		}
		a.get("type", &typeName)
		a.get("limit", &limit)
		if a.err != nil {
			return "", a.err
		}
		if limit < 1 {
			return "", fmt.Errorf("limit — от 1 до 50, получено %d", limit)
		}
		filter, err := kindByName(typeName)
		if err != nil {
			return "", err
		}
		if trim(query) == "" {
			return "", errors.New("Запрос не может быть пустым")
		}
		if filter == nil && preprocessorQueries[strings.ToLower(trim(strings.TrimPrefix(trim(query), "#")))] {
			return preprocessor + a.remark(), nil
		}
		x, err := b.index()
		if err != nil {
			return "", err
		}
		limit = min(limit, 50)
		found := x.search(query, filter, min(limit+1, 50))
		text := x.searchResults(found[:min(len(found), limit)], len(found) > limit)
		if name := trim(query); len(found) > 0 && !strings.ContainsAny(name, " .\t\n") && !x.known(name) {
			text = "Точного имени «" + name + "» в справке нет. Близкое:\n" + text
		}
		text = x.withTopics(text, query, filter, len(found) == 0)
		return text + a.remark(), nil
	}
	return "", errUnknownTool
}

func kindByName(name string) (*kind, error) {
	switch strings.ToLower(trim(name)) {
	case "", "null", "all", "any", "все", "любой":
		return nil, nil
	case "type", "object", "class", "datatype", "объект", "класс", "тип", "структура", "данные":
		return only(aType), nil
	case "method", "метод", "функция", "процедура":
		return only(aMethod), nil
	case "property", "свойство", "реквизит", "поле", "атрибут":
		return only(aProperty), nil
	}
	return nil, errors.New("Неизвестный тип '" + name + "' искомого элемента")
}

// --- стандартный ввод-вывод

func serveStdio(b *book, in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 1<<16)
	var write sync.Mutex
	var calls sync.WaitGroup
	defer calls.Wait() // клиент закрыл ввод: дописываем начатые ответы и выходим
	for {
		message, err := reader.ReadBytes('\n')
		if message = []byte(trim(string(message))); len(message) > 0 {
			calls.Add(1)
			go func() {
				defer calls.Done()
				if answer := b.handle(message); answer != nil {
					write.Lock()
					defer write.Unlock()
					_ = encode(out, answer)
				}
			}()
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func encode(out io.Writer, answer *response) error {
	e := json.NewEncoder(out)
	e.SetEscapeHTML(false)
	return e.Encode(answer)
}

// --- HTTP

const maxRequest = 1 << 20

func (s *shelf) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !allowedOrigin(r.Header.Get("Origin")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	version, ok := strings.CutPrefix(r.URL.Path, "/mcp")
	if !ok || version != "" && version[0] != '/' {
		http.NotFound(w, r)
		return
	}
	b, err := s.book(strings.Trim(version, "/"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost { // поток событий от сервера и сессии не нужны
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	message, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		http.Error(w, "запрос слишком большой или оборван", http.StatusBadRequest)
		return
	}
	answer := b.handle(message)
	if answer == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if answer.Error != nil && answer.Error.Code == -32700 {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = encode(w, answer)
}

// allowedOrigin не даёт чужим сайтам обращаться к серверу через браузер пользователя (DNS rebinding).
// Обычные клиенты MCP заголовок Origin не присылают.
func allowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	for _, allowed := range strings.Split(os.Getenv("MCP_ALLOWED_ORIGINS"), ",") {
		if allowed = strings.TrimRight(trim(allowed), "/"); allowed != "" && strings.EqualFold(allowed, origin) {
			return true
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// --- чего нет в файле справки

var preprocessorQueries = set("инструкции препроцессора", "толстыйклиентуправляемоеприложение", "thickclientmanagedapplication",
	"толстыйклиентобычноеприложение", "thickclientordinaryapplication", "тонкийклиент", "thinclient", "вебклиент", "webclient")

const preprocessor = `## Инструкции препроцессора BSL

| Условие ` + "`#Если`" + ` | Английское имя | Файловый режим | Клиент-серверный режим |
| --- | --- | --- | --- |
| ТолстыйКлиентУправляемоеПриложение | ThickClientManagedApplication | Клиентская и серверная части толстого клиента в управляемом режиме | Клиентская часть толстого клиента в управляемом режиме |
| ТолстыйКлиентОбычноеПриложение | ThickClientOrdinaryApplication | Клиентская и серверная части толстого клиента в обычном режиме | Клиентская часть толстого клиента в обычном режиме |
| ТонкийКлиент | ThinClient | Клиентская часть тонкого клиента | Клиентская часть тонкого клиента |
| ВебКлиент | WebClient | Клиентская часть веб-клиента | Клиентская часть веб-клиента |

[Руководство разработчика 1С:Предприятия 8.3.27, раздел 4.8.1.2](https://1c-dn.com/library/tutorials/1c_enterprise_developer_guide_8_3_27/?sphrase_id=1808293)`
