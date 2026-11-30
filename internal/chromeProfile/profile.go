// Package chromeprofile разбирает папку профиля Chrome (…\User Data\Default)
// и выдаёт понятный отчёт: учётная запись, история, загрузки, закладки,
// поисковые запросы, сайты с сохранёнными входами и автозаполнение.
//
// Пароли, значения cookie и номера карт НЕ расшифровываются и не выводятся:
// они зашифрованы ключом учётной записи Windows пользователя, и показывать их
// значило бы извлекать чужие учётные данные. Отчёт показывает только, для каких
// сайтов вход сохранён (сайт и логин), без самих паролей.
package chromeprofile

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// maxRows — максимум строк в одном разделе отчёта.
const maxRows = 1000

// Field — пара «название: значение» для сводки профиля.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Section — таблица отчёта (история, загрузки, входы и т.д.).
type Section struct {
	Title   string     `json:"title"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Total   int        `json:"total"`          // всего записей (может быть больше показанных)
	Note    string     `json:"note,omitempty"` // пояснение, если раздел не прочитан
}

// Report — весь разбор профиля.
type Report struct {
	Profile  []Field   `json:"profile"`
	Sections []Section `json:"sections"`
	Notes    []string  `json:"notes"` // файлы, которые не удалось прочитать
}

// KnownFiles — файлы профиля, которые читает декодер (плюс их спутники WAL).
// Порядок — порядок разделов в отчёте.
var KnownFiles = []string{"Preferences", "Bookmarks", "History", "Login Data", "Web Data"}

// IsProfileDir сообщает, похожа ли папка на профиль Chrome: есть Preferences и
// хотя бы одна из знакомых баз.
func IsProfileDir(names []string) bool {
	has := map[string]bool{}
	for _, name := range names {
		has[name] = true
	}
	return has["Preferences"] && (has["History"] || has["Bookmarks"] || has["Login Data"] || has["Web Data"])
}

// Decode разбирает папку dir с копиями файлов профиля. Отсутствующие файлы
// пропускаются с пометкой — разбор не прерывается.
func Decode(dir string) Report {
	var report Report
	exists := func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !info.IsDir()
	}

	if exists("Preferences") {
		report.Profile = decodePreferences(filepath.Join(dir, "Preferences"), &report)
	} else {
		report.Notes = append(report.Notes, "Файл Preferences не найден — сведения об учётной записи недоступны.")
	}

	addSection := func(name, missing string, read func(*sql.DB) Section) {
		if !exists(name) {
			report.Notes = append(report.Notes, missing)
			return
		}
		db, err := openDB(filepath.Join(dir, name))
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: не удалось открыть (%v).", name, err))
			return
		}
		defer db.Close()
		report.Sections = append(report.Sections, read(db))
	}

	addSection("History", "База History не найдена — история и загрузки недоступны.", func(db *sql.DB) Section {
		report.Sections = append(report.Sections, readDownloads(db), readSearches(db))
		return readHistory(db)
	})
	if exists("Bookmarks") {
		report.Sections = append(report.Sections, readBookmarks(filepath.Join(dir, "Bookmarks")))
	}
	addSection("Login Data", "База Login Data не найдена — сайты с сохранёнными входами недоступны.", readLogins)
	addSection("Web Data", "База Web Data не найдена — автозаполнение недоступно.", readAutofill)

	orderSections(&report)
	return report
}

var sectionOrder = map[string]int{
	"История посещений": 0, "Загрузки": 1, "Поисковые запросы": 2, "Закладки": 3,
	"Сайты с сохранёнными входами": 4, "Автозаполнение форм": 5, "Адреса автозаполнения": 6,
}

func orderSections(report *Report) {
	sort.SliceStable(report.Sections, func(i, j int) bool {
		return sectionOrder[report.Sections[i].Title] < sectionOrder[report.Sections[j].Title]
	})
}

func openDB(path string) (*sql.DB, error) {
	// immutable=1 — файл-снимок не меняется: SQLite не берёт блокировок и не
	// пытается восстановить WAL. mode=ro — только чтение.
	dsn := "file:" + filepath.ToSlash(path) + "?mode=ro&immutable=1"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// epochDiffSeconds — секунд между эпохами Chrome (1601-01-01) и Unix (1970-01-01).
const epochDiffSeconds = 11644473600

// chromeTime переводит время Chrome (микросекунды с 1601-01-01 UTC) в local.
// Через UnixMicro, а не Duration: микросекунды × 1000 нс переполнили бы int64.
func chromeTime(micros int64) time.Time {
	if micros <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(micros - epochDiffSeconds*1_000_000).Local()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("02.01.2006 15:04")
}

func formatBytes(size int64) string {
	switch {
	case size <= 0:
		return ""
	case size < 1024:
		return fmt.Sprintf("%d Б", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.0f КБ", float64(size)/1024)
	case size < 1024*1024*1024:
		return comma(fmt.Sprintf("%.1f МБ", float64(size)/(1024*1024)))
	default:
		return comma(fmt.Sprintf("%.2f ГБ", float64(size)/(1024*1024*1024)))
	}
}

// comma — десятичная запятая вместо точки (русское оформление).
func comma(value string) string {
	return strings.Replace(value, ".", ",", 1)
}

// --- Preferences (JSON) ---------------------------------------------------

func decodePreferences(path string, report *Report) []Field {
	data, err := os.ReadFile(path)
	if err != nil {
		report.Notes = append(report.Notes, "Preferences не прочитан: "+err.Error())
		return nil
	}
	var prefs struct {
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
		AccountInfo []struct {
			Email    string `json:"email"`
			FullName string `json:"full_name"`
		} `json:"account_info"`
		Intl struct {
			AcceptLanguages string `json:"accept_languages"`
		} `json:"intl"`
		Download struct {
			DefaultDirectory string `json:"default_directory"`
		} `json:"download"`
		DefaultSearch struct {
			Data struct {
				ShortName string `json:"short_name"`
			} `json:"default_search_provider_data"`
		} `json:"default_search_provider"`
	}
	if err := json.Unmarshal(data, &prefs); err != nil {
		report.Notes = append(report.Notes, "Preferences повреждён или зашифрован: "+err.Error())
		return nil
	}
	var fields []Field
	add := func(name, value string) {
		if strings.TrimSpace(value) != "" {
			fields = append(fields, Field{Name: name, Value: value})
		}
	}
	add("Имя профиля", prefs.Profile.Name)
	for i, account := range prefs.AccountInfo {
		label := "Учётная запись Google"
		if len(prefs.AccountInfo) > 1 {
			label = fmt.Sprintf("Учётная запись Google %d", i+1)
		}
		value := account.Email
		if account.FullName != "" {
			value = strings.TrimSpace(account.FullName + " — " + account.Email)
		}
		add(label, value)
	}
	if len(prefs.AccountInfo) == 0 {
		add("Учётная запись Google", "вход в аккаунт не выполнен")
	}
	add("Язык интерфейса", prefs.Intl.AcceptLanguages)
	add("Папка загрузок", prefs.Download.DefaultDirectory)
	add("Поиск по умолчанию", prefs.DefaultSearch.Data.ShortName)
	return fields
}

// --- History (SQLite) -----------------------------------------------------

func readHistory(db *sql.DB) Section {
	section := Section{Title: "История посещений", Columns: []string{"Сайт", "Заголовок", "Посещений", "Последний раз"}}
	if err := db.QueryRow(`SELECT COUNT(*) FROM urls`).Scan(&section.Total); err != nil {
		return failed(section, err)
	}
	rows, err := db.Query(`SELECT url, title, visit_count, last_visit_time FROM urls ORDER BY last_visit_time DESC LIMIT ?`, maxRows)
	if err != nil {
		return failed(section, err)
	}
	defer rows.Close()
	for rows.Next() {
		var url, title string
		var visits, last int64
		if err := rows.Scan(&url, &title, &visits, &last); err != nil {
			return failed(section, err)
		}
		section.Rows = append(section.Rows, []string{url, title, fmt.Sprintf("%d", visits), formatTime(chromeTime(last))})
	}
	return section
}

func readDownloads(db *sql.DB) Section {
	section := Section{Title: "Загрузки", Columns: []string{"Файл", "Откуда", "Когда", "Размер"}}
	rows, err := db.Query(`SELECT target_path, tab_url, start_time, total_bytes FROM downloads ORDER BY start_time DESC LIMIT ?`, maxRows)
	if err != nil {
		return failed(section, err)
	}
	defer rows.Close()
	for rows.Next() {
		var target, tabURL string
		var start, total int64
		if err := rows.Scan(&target, &tabURL, &start, &total); err != nil {
			return failed(section, err)
		}
		section.Rows = append(section.Rows, []string{target, tabURL, formatTime(chromeTime(start)), formatBytes(total)})
	}
	section.Total = len(section.Rows)
	return section
}

func readSearches(db *sql.DB) Section {
	section := Section{Title: "Поисковые запросы", Columns: []string{"Запрос", "Последний раз"}}
	rows, err := db.Query(`
		SELECT k.term, MAX(u.last_visit_time)
		FROM keyword_search_terms k JOIN urls u ON u.id = k.url_id
		GROUP BY k.term ORDER BY MAX(u.last_visit_time) DESC LIMIT ?`, maxRows)
	if err != nil {
		return failed(section, err)
	}
	defer rows.Close()
	for rows.Next() {
		var term string
		var last int64
		if err := rows.Scan(&term, &last); err != nil {
			return failed(section, err)
		}
		section.Rows = append(section.Rows, []string{term, formatTime(chromeTime(last))})
	}
	section.Total = len(section.Rows)
	return section
}

// --- Bookmarks (JSON) -----------------------------------------------------

func readBookmarks(path string) Section {
	section := Section{Title: "Закладки", Columns: []string{"Папка", "Название", "Адрес"}}
	data, err := os.ReadFile(path)
	if err != nil {
		return failed(section, err)
	}
	var file struct {
		Roots map[string]bookmarkNode `json:"roots"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return failed(section, err)
	}
	rootNames := map[string]string{
		"bookmark_bar": "Панель закладок", "other": "Другие закладки", "synced": "Мобильные закладки",
	}
	for _, key := range []string{"bookmark_bar", "other", "synced"} {
		node, ok := file.Roots[key]
		if !ok {
			continue
		}
		walkBookmarks(node, rootNames[key], &section)
	}
	section.Total = len(section.Rows)
	return section
}

type bookmarkNode struct {
	Type     string         `json:"type"`
	Name     string         `json:"name"`
	URL      string         `json:"url"`
	Children []bookmarkNode `json:"children"`
}

func walkBookmarks(node bookmarkNode, folder string, section *Section) {
	if len(section.Rows) >= maxRows {
		return
	}
	if node.Type == "url" {
		section.Rows = append(section.Rows, []string{folder, node.Name, node.URL})
		return
	}
	childFolder := folder
	if node.Name != "" && folder != node.Name {
		childFolder = strings.TrimPrefix(folder+" / "+node.Name, " / ")
	}
	for _, child := range node.Children {
		walkBookmarks(child, childFolder, section)
	}
}

// --- Login Data (SQLite) — только сайт и логин, без паролей ----------------

func readLogins(db *sql.DB) Section {
	section := Section{
		Title:   "Сайты с сохранёнными входами",
		Columns: []string{"Сайт", "Логин", "Входов", "Сохранён"},
		Note:    "Пароли зашифрованы ключом учётной записи Windows и не показываются.",
	}
	rows, err := db.Query(`SELECT origin_url, username_value, times_used, date_created FROM logins ORDER BY date_created DESC LIMIT ?`, maxRows)
	if err != nil {
		return failed(section, err)
	}
	defer rows.Close()
	for rows.Next() {
		var origin, username string
		var timesUsed, created int64
		if err := rows.Scan(&origin, &username, &timesUsed, &created); err != nil {
			return failed(section, err)
		}
		section.Rows = append(section.Rows, []string{origin, username, fmt.Sprintf("%d", timesUsed), formatTime(chromeTime(created))})
	}
	section.Total = len(section.Rows)
	return section
}

// --- Web Data (SQLite) — автозаполнение, без номеров карт ------------------

func readAutofill(db *sql.DB) Section {
	section := Section{Title: "Автозаполнение форм", Columns: []string{"Поле", "Значение", "Использований"}}
	rows, err := db.Query(`SELECT name, value, count FROM autofill ORDER BY count DESC, name LIMIT ?`, maxRows)
	if err != nil {
		return failed(section, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, value string
		var count int64
		if err := rows.Scan(&name, &value, &count); err != nil {
			return failed(section, err)
		}
		section.Rows = append(section.Rows, []string{name, value, fmt.Sprintf("%d", count)})
	}
	section.Total = len(section.Rows)
	return section
}

func failed(section Section, err error) Section {
	section.Rows = nil
	section.Note = "Раздел не прочитан: " + err.Error()
	return section
}
