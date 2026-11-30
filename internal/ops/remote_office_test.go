package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	constandstruct "filesearch-admin/internal/constAndStruct"
	remotefunc "filesearch-admin/internal/remoteFunc"
)

func TestOpenKindOf(t *testing.T) {
	cases := map[string]string{
		"report.xlsx": OpenWithApp, "Фото.JPG": OpenWithApp, "скан.pdf": OpenWithApp, "архив.zip": OpenWithApp,
		"run.bat": OpenWithNotepad, "deploy.PS1": OpenWithNotepad, "macro.vbs": OpenWithNotepad,
		"setup.exe": OpenBlocked, "Ярлык.lnk": OpenBlocked, "install.msi": OpenBlocked, "disk.iso": OpenBlocked,
	}
	for name, want := range cases {
		if got := OpenKindOf(name); got != want {
			t.Errorf("OpenKindOf(%q) = %q, ждали %q", name, got, want)
		}
	}
}

func TestLocalFileName(t *testing.T) {
	cases := map[string]string{
		"отчёт.pdf":         "отчёт.pdf",
		`..\..\evil.txt`:    "evil.txt",
		"a:b?c*.txt":        "a_b_c_.txt",
		"name. ":            "name",
		"":                  "файл",
		"..":                "файл",
		"tab\there.txt":     "tab_here.txt",
		"C:/Users/x/a.docx": "a.docx",
	}
	for name, want := range cases {
		if got := LocalFileName(name); got != want {
			t.Errorf("LocalFileName(%q) = %q, ждали %q", name, got, want)
		}
	}
}

func TestCanEditInternalDocument(t *testing.T) {
	for _, path := range []string{"report.xlsx", "document.DOCX"} {
		if !CanEditInternalDocument(path) {
			t.Fatalf("CanEditInternalDocument(%q) = false", path)
		}
	}
	for _, path := range []string{"legacy.xls", "legacy.doc", "slides.pptx", "script.ps1"} {
		if CanEditInternalDocument(path) {
			t.Fatalf("CanEditInternalDocument(%q) = true", path)
		}
	}
}

// remoteSample создаёт «файл на компьютере пользователя» и его запись из
// сканирования; connectRemoteShare подменяется на этот локальный путь.
func remoteSample(t *testing.T, name, content string) constandstruct.RemoteFile {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	original := connectRemoteShare
	connectRemoteShare = func(ctx context.Context, target, user, password, remotePath string) (*remotefunc.RemoteShare, string, error) {
		return nil, path, nil
	}
	t.Cleanup(func() { connectRemoteShare = original })
	return constandstruct.RemoteFile{
		Name: name, FullPath: `C:\Users\4104\Desktop\` + name, Size: info.Size(),
		LastWriteTimeUTC: info.ModTime().UTC().Format(time.RFC3339Nano),
	}
}

func fetchSync(t *testing.T, file constandstruct.RemoteFile, dest string, limit int64) (string, error, string) {
	t.Helper()
	sink, journal := collectJournal()
	type result struct {
		path string
		err  error
	}
	done := make(chan result, 1)
	if !FetchRemoteFile(context.Background(), "192.168.20.22", `CORP\admin`, "пароль", file, dest, limit, sink,
		func(path string, err error) { done <- result{path, err} }) {
		t.Fatalf("копирование не запустилось:\n%s", journal())
	}
	r := <-done
	WaitForOperations(context.Background())
	return r.path, r.err, journal()
}

func TestFetchRemoteFileCopiesWholeFile(t *testing.T) {
	file := remoteSample(t, "Пр.Хуззятова.pdf", "%PDF-1.4 содержимое")
	dest := filepath.Join(t.TempDir(), "копии")
	path, err, journal := fetchSync(t, file, dest, 0)
	if err != nil {
		t.Fatalf("ошибка: %v\n%s", err, journal)
	}
	data, _ := os.ReadFile(path)
	if filepath.Base(path) != "Пр.Хуззятова.pdf" || string(data) != "%PDF-1.4 содержимое" {
		t.Fatalf("копия %q: %q", path, data)
	}
	mustContain(t, journal, "«Пр.Хуззятова.pdf» скопирован с 192.168.20.22")
	if strings.Contains(journal, "пароль") {
		t.Fatal("пароль попал в журнал")
	}
}

func TestFetchRemoteFileHeadOnly(t *testing.T) {
	file := remoteSample(t, "big.log", strings.Repeat("x", 1000))
	path, err, journal := fetchSync(t, file, t.TempDir(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Size() != 100 {
		t.Fatalf("ждали 100 байт, получили %d", info.Size())
	}
	mustContain(t, journal, "загружено начало «big.log»")
}

func TestFetchRemoteFileRejectsChangedFile(t *testing.T) {
	file := remoteSample(t, "a.txt", "abc")
	file.Size = 999
	_, err, journal := fetchSync(t, file, t.TempDir(), 0)
	if err == nil || !strings.Contains(err.Error(), "просканируйте папку повторно") {
		t.Fatalf("ждали отказ из-за изменённого файла: %v\n%s", err, journal)
	}
}

func TestOpenRemoteOriginalBacksUpLocally(t *testing.T) {
	file := remoteSample(t, "отчёт.xlsx", "книга")
	var opened, openedKind string
	originalOpen := openLocalFile
	openLocalFile = func(path, kind string) error { opened, openedKind = path, kind; return nil }
	t.Cleanup(func() { openLocalFile = originalOpen })

	backupDir := filepath.Join(t.TempDir(), "резерв")
	sink, journal := collectJournal()
	done := make(chan *RemoteOfficeSession, 1)
	if !OpenRemoteOriginal(context.Background(), "192.168.20.22", `CORP\admin`, "пароль", file, backupDir, sink,
		func(session *RemoteOfficeSession, err error) {
			if err != nil {
				t.Errorf("ошибка: %v", err)
			}
			done <- session
		}) {
		t.Fatal("правка не запустилась")
	}
	session := <-done
	WaitForOperations(context.Background())
	if session == nil || opened == "" || openedKind != OpenWithApp {
		t.Fatalf("оригинал не открыт: %+v %q %q", session, opened, openedKind)
	}
	backup, _ := os.ReadFile(session.BackupPath)
	if filepath.Dir(session.BackupPath) != backupDir || string(backup) != "книга" {
		t.Fatalf("резервная копия %q: %q", session.BackupPath, backup)
	}
	mustContain(t, journal(), "открыт в программе по умолчанию", "резервная копия до правки")
	if !HasOpenExternalDocumentSessions() {
		t.Fatal("сеанс правки должен считаться открытым")
	}
	if err := session.Close(); err != nil || HasOpenExternalDocumentSessions() {
		t.Fatalf("закрытие сеанса: %v", err)
	}
}

func TestOpenRemoteOriginalRefusesPrograms(t *testing.T) {
	sink, journal := collectJournal()
	file := constandstruct.RemoteFile{Name: "setup.exe", FullPath: `C:\Temp\setup.exe`, Size: 1}
	if OpenRemoteOriginal(context.Background(), "192.168.20.22", `CORP\admin`, "пароль", file, t.TempDir(), sink, nil) {
		t.Fatal("программа не должна открываться")
	}
	mustContain(t, journal(), "программа или ярлык")
}

func TestPrepareRemoteDocumentBackupRejectsChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.xlsx")
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := constandstruct.RemoteFile{
		Name: "report.xlsx", FullPath: path, Size: 1,
		LastWriteTimeUTC: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := prepareRemoteDocumentBackup(context.Background(), path, file, t.TempDir()); err == nil {
		t.Fatal("ожидалась ошибка устаревшего снимка файла")
	}
}
