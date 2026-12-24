**Пробный выпуск.** Сервер переписан на Go, Java больше не нужна. Стабильной версией остаётся [1.0.3](https://github.com/r-khusiainov/1c-spravka-mcp/releases/tag/v1.0.3).

### Главное

- Один исполняемый файл для Windows, Linux или macOS.
- Первый ответ через 2,4 с после запуска вместо 22,5 с, память 142 МБ вместо 591 МБ (машина с двумя ядрами, справка 8.3.27).
- Инструментов теперь два. `lookup` возвращает карточки сразу по списку имён, `search` ищет, когда имя неизвестно.
- На неточное имя приходит карточка похожего, вместе с устаревшим — его замена.
- Один сервер отдаёт справку нескольких версий платформы: `/mcp` — самая новая, `/mcp/8.3.24` — выбранная.

### Перед обновлением

- **Общий сервер и расширение обновляйте вместе**: расширение 1.0 не работает с сервером 2.0, и наоборот.
- Инструментов `info`, `getMember`, `getMembers` и `getConstructors` больше нет. Если они названы в `AGENTS.md`, `CLAUDE.md` или правилах Cursor, замените их на `lookup`.
- Расширение Claude Desktop — только для Windows. На macOS и Linux подключайте программу.
- Нет режима `sse` и файлов Docker.

Подробнее — [«Переход с 1.0»](https://github.com/r-khusiainov/1c-spravka-mcp/tree/go#переход-с-10).

### Какой файл скачать

| Файл | Для чего |
|---|---|
| `1c-spravka-mcp-….mcpb` | расширение Claude Desktop для Windows |
| `1c-spravka-windows-amd64.exe` | Codex, Cursor, Claude Code в Windows |
| `1c-spravka-linux-amd64`, `1c-spravka-linux-arm64` | Linux, общий сервер |
| `1c-spravka-darwin-arm64`, `1c-spravka-darwin-amd64` | macOS: Apple Silicon или Intel |

Программы не подписаны, поэтому Windows и macOS могут показать предупреждение. Нашли ошибку — напишите в [Issues](https://github.com/r-khusiainov/1c-spravka-mcp/issues): какой был запрос и что ответил сервер.
