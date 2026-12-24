package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// remote передаёт вызовы инструментов общему серверу справки версии 2.0 или новее.
// Подключение и список инструментов обслуживаются на месте, поэтому недоступный сервер не мешает клиенту запуститься.
type remote struct {
	url    string
	client *http.Client
}

func newRemote(address string) (*remote, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("адрес сервера «%s» неверен, нужен вид http://<сервер>:<порт>/mcp", address)
	}
	return &remote{address, &http.Client{Timeout: 2 * time.Minute}}, nil
}

func (r *remote) call(params json.RawMessage) any {
	result, err := r.send(params)
	if err == nil {
		return result
	}
	return map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "❌ Справка 1С недоступна: " + err.Error() + "."}}}
}

func (r *remote) send(params json.RawMessage) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": params})
	request, err := http.NewRequest(http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	answer, err := r.client.Do(request)
	var network *net.OpError
	if errors.As(err, &network) {
		return nil, fmt.Errorf("сервер %s не отвечает", r.url)
	}
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	data, err := io.ReadAll(answer.Body)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") { // ответ бывает и простым JSON, и потоком событий
		line = trim(strings.TrimPrefix(trim(line), "data:"))
		var message struct {
			Result json.RawMessage
			Error  *rpcError
		}
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &message) != nil {
			continue
		}
		if message.Error != nil {
			return nil, fmt.Errorf("сервер %s ответил «%s». Нужен сервер 1c-spravka-mcp 2.0 или новее", r.url, message.Error.Message)
		}
		if message.Result != nil {
			return message.Result, nil
		}
	}
	return nil, fmt.Errorf("сервер %s ответил с кодом %d, это не сервер справки", r.url, answer.StatusCode)
}
