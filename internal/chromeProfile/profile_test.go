package chromeprofile

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// chromeMicros — время Chrome (мкс с 1601) для заданной даты.
func chromeMicros(t time.Time) int64 {
	base := time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)
	return t.UTC().Sub(base).Microseconds()
}

func makeDB(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

func buildProfile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Preferences"), []byte(`{
		"profile": {"name": "Иван"},
		"account_info": [{"email": "ivanov@corp.ru", "full_name": "Иван Иванов"}],
		"intl": {"accept_languages": "ru,en-US"},
		"download": {"default_directory": "C:\\Users\\4104\\Downloads"},
		"default_search_provider": {"default_search_provider_data": {"short_name": "Yandex"}}
	}`), 0o600)
	os.WriteFile(filepath.Join(dir, "Bookmarks"), []byte(`{
		"roots": {
			"bookmark_bar": {"type":"folder","name":"","children":[
				{"type":"url","name":"1С портал","url":"https://1c.ru"},
				{"type":"folder","name":"Работа","children":[{"type":"url","name":"Почта","url":"https://mail.corp.ru"}]}
			]},
			"other": {"type":"folder","name":"","children":[]}
		}
	}`), 0o600)

	last := chromeMicros(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC))
	makeDB(t, filepath.Join(dir, "History"),
		`CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT, title TEXT, visit_count INT, last_visit_time INT)`,
		`INSERT INTO urls VALUES (1,'https://ya.ru','Яндекс',12,`+itoa(last)+`)`,
		`INSERT INTO urls VALUES (2,'https://1c.ru','1С',3,`+itoa(last-1000000)+`)`,
		`CREATE TABLE downloads (id INTEGER PRIMARY KEY, target_path TEXT, tab_url TEXT, start_time INT, received_bytes INT, total_bytes INT)`,
		`INSERT INTO downloads VALUES (1,'C:\\Users\\4104\\Downloads\\act.pdf','https://corp.ru/act',`+itoa(last)+`,2048000,2048000)`,
		`CREATE TABLE keyword_search_terms (keyword_id INT, url_id INT, term TEXT)`,
		`INSERT INTO keyword_search_terms VALUES (1,1,'как закрыть 1с')`,
	)
	makeDB(t, filepath.Join(dir, "Login Data"),
		`CREATE TABLE logins (origin_url TEXT, username_value TEXT, password_value BLOB, times_used INT, date_created INT)`,
		`INSERT INTO logins VALUES ('https://corp.ru/','ivanov',X'DEADBEEF',5,`+itoa(last)+`)`,
	)
	makeDB(t, filepath.Join(dir, "Web Data"),
		`CREATE TABLE autofill (name TEXT, value TEXT, count INT)`,
		`INSERT INTO autofill VALUES ('email','ivanov@corp.ru',9)`,
		`INSERT INTO autofill VALUES ('phone','+7 900 000 00 00',4)`,
	)
	return dir
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestDecodeFullProfile(t *testing.T) {
	report := Decode(buildProfile(t))
	if len(report.Notes) != 0 {
		t.Fatalf("неожиданные замечания: %v", report.Notes)
	}
	profile := fieldMap(report.Profile)
	if profile["Имя профиля"] != "Иван" || profile["Учётная запись Google"] != "Иван Иванов — ivanov@corp.ru" {
		t.Fatalf("сводка профиля: %#v", profile)
	}
	if profile["Поиск по умолчанию"] != "Yandex" {
		t.Fatalf("поиск: %#v", profile)
	}

	sections := sectionMap(report)
	history := sections["История посещений"]
	if history.Total != 2 || history.Rows[0][0] != "https://ya.ru" || history.Rows[0][2] != "12" {
		t.Fatalf("история: %+v", history)
	}
	if history.Rows[0][3] == "" {
		t.Fatal("время последнего посещения не разобрано")
	}
	if dl := sections["Загрузки"]; len(dl.Rows) != 1 || dl.Rows[0][3] != "2,0 МБ" {
		t.Fatalf("загрузки: %+v", dl)
	}
	if s := sections["Поисковые запросы"]; len(s.Rows) != 1 || s.Rows[0][0] != "как закрыть 1с" {
		t.Fatalf("поиск: %+v", s)
	}
	bm := sections["Закладки"]
	if len(bm.Rows) != 2 || bm.Rows[1][0] != "Панель закладок / Работа" || bm.Rows[1][1] != "Почта" {
		t.Fatalf("закладки: %+v", bm.Rows)
	}
	logins := sections["Сайты с сохранёнными входами"]
	if len(logins.Rows) != 1 || logins.Rows[0][1] != "ivanov" || logins.Note == "" {
		t.Fatalf("входы: %+v", logins)
	}
	for _, row := range logins.Rows {
		for _, cell := range row {
			if strings.Contains(strings.ToLower(cell), "deadbeef") || strings.Contains(cell, "пароль:") {
				t.Fatalf("пароль просочился: %v", row)
			}
		}
	}
	if af := sections["Автозаполнение форм"]; af.Rows[0][1] != "ivanov@corp.ru" {
		t.Fatalf("автозаполнение: %+v", af)
	}
}

func TestDecodeMissingFiles(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Preferences"), []byte(`{"profile":{"name":"Петр"}}`), 0o600)
	report := Decode(dir)
	if fieldMap(report.Profile)["Имя профиля"] != "Петр" {
		t.Fatal("имя профиля не прочитано")
	}
	if len(report.Notes) == 0 {
		t.Fatal("ожидались замечания о недостающих базах")
	}
	if len(report.Sections) != 0 {
		t.Fatalf("без баз разделов быть не должно: %+v", report.Sections)
	}
}

func TestIsProfileDir(t *testing.T) {
	if !IsProfileDir([]string{"Preferences", "History", "Login Data"}) {
		t.Fatal("профиль не распознан")
	}
	if IsProfileDir([]string{"report.docx", "фото.jpg"}) {
		t.Fatal("обычная папка принята за профиль")
	}
}

func fieldMap(fields []Field) map[string]string {
	m := map[string]string{}
	for _, f := range fields {
		m[f.Name] = f.Value
	}
	return m
}

func sectionMap(report Report) map[string]Section {
	m := map[string]Section{}
	for _, s := range report.Sections {
		m[s.Title] = s
	}
	return m
}
