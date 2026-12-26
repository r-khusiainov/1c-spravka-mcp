// 1c-spravka — справка платформы 1С:Предприятие для ИИ-агентов по протоколу MCP. Один исполняемый файл без внешних зависимостей.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var programVersion = "2.0.0-dev"

const helpFile = "shcntx_ru.hbk"

// book — справка одной версии платформы. Загружается при первом обращении и остаётся в памяти.
type book struct {
	version string // «8.3.27.1606»; пусто, если версии нет в пути
	path    string
	once    sync.Once
	loaded  *index
	hints   bool
	remote  *remote // вместо своей справки — общий сервер
	err     error
}

func (b *book) index() (*index, error) {
	b.once.Do(func() {
		started := time.Now()
		m, err := loadModel(b.path)
		if err != nil {
			b.err = err
			log.Printf("Справка не загружена: %v", err)
			return
		}
		b.loaded = newIndex(m)
		b.loaded.language = loadLanguage(filepath.Dir(b.path))
		log.Printf("Справка%s загружена за %d мс: методов %d, свойств %d, типов %d, файл %s",
			strings.TrimRight(" "+b.version, " "), time.Since(started).Milliseconds(), len(m.methods), len(m.properties), len(m.types), b.path)
		debug.FreeOSMemory() // разбор занимает заметно больше памяти, чем готовый индекс
	})
	return b.loaded, b.err
}

// shelf — все найденные версии, от новой к старой.
type shelf struct{ books []*book }

// book выбирает версию: пусто — самая новая, «8.3.24» — новейшая сборка 8.3.24.
func (s *shelf) book(version string) (*book, error) {
	for _, b := range s.books {
		if version == "" || b.version == version || strings.HasPrefix(b.version, version+".") {
			return b, nil
		}
	}
	return nil, fmt.Errorf("справки версии %s нет. Есть: %s", version, s)
}

func (s *shelf) has(version string) bool {
	for _, b := range s.books {
		if b.version == version {
			return true
		}
	}
	return false
}

func (s *shelf) String() string {
	names := make([]string, len(s.books))
	for i, b := range s.books {
		names[i] = b.version
		if b.version == "" {
			names[i] = b.path
		}
	}
	return strings.Join(names, ", ")
}

var versionFolder = regexp.MustCompile(`^\d+\.\d+\.\d+(\.\d+)?$`)

// findBooks ищет файлы справки в каталоге: подходят каталог платформы, каталог со всеми версиями и сам файл.
func findBooks(root string) ([]*book, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(root); err == nil { // каталог-ссылку обход не раскрывает
		root = real
	}
	var books []*book
	add := func(path string) {
		full, err := filepath.Abs(path)
		if err != nil {
			full = path
		}
		b := &book{path: path}
		for _, part := range strings.FieldsFunc(full, func(r rune) bool { return r == '/' || r == '\\' }) {
			if versionFolder.MatchString(part) {
				b.version = part
			}
		}
		books = append(books, b)
	}
	if !info.IsDir() {
		add(root)
		return books, nil
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root { // каталог без права чтения не мешает остальным
				return fs.SkipDir
			}
			return err
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), helpFile) {
			add(path)
		}
		return nil
	})
	return books, err
}

// newer: файл без версии в пути — основной, его положили в каталог явно.
func newer(a, b string) bool {
	if a == "" || b == "" {
		return a == "" && b != ""
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		p, q := -1, -1
		if i < len(x) {
			p = atoi(x[i])
		}
		if i < len(y) {
			q = atoi(y[i])
		}
		if p != q {
			return p > q
		}
	}
	return false
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// usualFolders — куда платформу ставят по умолчанию.
func usualFolders() []string {
	folders := []string{"/opt/1cv8", "/Applications/1cv8.localized"}
	for _, name := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(name); root != "" {
			folders = append(folders, filepath.Join(root, "1cv8"))
		}
	}
	return folders
}

func newShelf(path string) (*shelf, error) {
	folders := []string{path}
	if path == "" {
		folders = usualFolders()
	}
	s := &shelf{}
	var failed error
	for _, folder := range folders {
		books, err := findBooks(folder)
		if err != nil {
			failed = err
		}
		for _, b := range books { // 32- и 64-разрядная платформа одной версии: справка одинакова
			if b.version == "" || !s.has(b.version) {
				s.books = append(s.books, b)
			}
		}
	}
	if len(s.books) == 0 {
		if path == "" {
			return nil, errors.New("установленная платформа 1С не найдена. Укажите каталог с файлом " + helpFile + " в --platform-path")
		}
		if failed != nil {
			return nil, failed
		}
		return nil, fmt.Errorf("в каталоге %s нет файла %s", path, helpFile)
	}
	sort.SliceStable(s.books, func(i, j int) bool { return newer(s.books[i].version, s.books[j].version) })
	return s, nil
}

// setting читает переменную окружения. Незаполненная настройка расширения Claude Desktop приходит как «${user_config.…}».
func setting(name string) string {
	value := trim(os.Getenv(name))
	if strings.HasPrefix(value, "${") {
		return ""
	}
	return value
}

func run() error {
	flags := flag.NewFlagSet("1c-spravka", flag.ContinueOnError)
	platform := flags.String("platform-path", setting("PLATFORM_CONTEXT_PATH"), "каталог платформы, каталог со всеми версиями или сам файл "+helpFile+"; без него ищется установленная платформа")
	version := flags.String("platform-version", setting("SPRAVKA_PLATFORM_VERSION"), "версия справки, например 8.3.24; по умолчанию самая новая")
	mode := flags.String("mode", "stdio", "stdio или http")
	host := flags.String("host", "127.0.0.1", "адрес для http; 0.0.0.0 открывает сервер в сеть")
	port := flags.Int("port", 8080, "порт для http")
	logFile := flags.String("log", os.Getenv("LOG_FILE"), "файл журнала; без него журнал идёт в stderr")
	server := flags.String("server-url", setting("SPRAVKA_SERVER_URL"), "адрес общего сервера справки: своя справка тогда не нужна, программа передаёт запросы ему")
	hint := flags.Bool("hints", false, "передать клиенту подробные правила работы со справкой (для Claude)")
	list := flags.Bool("list", false, "показать найденные версии справки и выйти")
	about := flags.Bool("version", false, "показать версию программы и выйти")
	if err := flags.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		os.Exit(2)
	}
	if *about {
		fmt.Println(programVersion)
		return nil
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("лишний параметр %q", flags.Arg(0))
	}
	if *logFile != "" {
		file, err := os.OpenFile(*logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer file.Close()
		log.SetOutput(file)
	}
	if *server != "" && !*list {
		if *mode != "stdio" {
			return errors.New("--server-url работает только с --mode stdio")
		}
		r, err := newRemote(*server)
		if err != nil {
			return err
		}
		return serveStdio(&book{remote: r, hints: *hint}, os.Stdin, os.Stdout)
	}
	s, err := newShelf(*platform)
	if err != nil {
		return err
	}
	if *list {
		for _, b := range s.books {
			fmt.Printf("%s\t%s\n", b.version, b.path)
		}
		return nil
	}
	b, err := s.book(*version)
	if err != nil {
		return err
	}
	b.hints = *hint
	go func() { _, _ = b.index() }() // на подключение и список инструментов сервер отвечает, не дожидаясь загрузки
	switch *mode {
	case "stdio":
		return serveStdio(b, os.Stdin, os.Stdout)
	case "http":
		if *version != "" { // выбранная версия открывается по адресу /mcp
			for i, other := range s.books {
				if other == b {
					copy(s.books[1:i+1], s.books[:i])
					s.books[0] = b
				}
			}
		}
		address := *host + ":" + strconv.Itoa(*port)
		log.Printf("Адрес http://%s/mcp, версии справки: %s", address, s)
		server := &http.Server{Addr: address, Handler: s, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
		return server.ListenAndServe()
	}
	return fmt.Errorf("--mode — stdio или http, получено %q", *mode)
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}
