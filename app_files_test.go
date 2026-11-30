package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	constandstruct "filesearch-admin/internal/constAndStruct"
	filepreview "filesearch-admin/internal/filePreview"
)

func TestFileMiddlewareServesOnlyIssuedFiles(t *testing.T) {
	app := NewApp()
	dir := t.TempDir()
	image := filepath.Join(dir, "фото.png")
	os.WriteFile(image, []byte("\x89PNG"), 0o600)
	secret := filepath.Join(dir, "secret.txt")
	os.WriteFile(secret, []byte("секрет"), 0o600)

	handler := app.fileMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	get := func(path string) int {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder.Code
	}
	if code := get(remoteFilePrefix + app.serveFile(image) + "/x.png"); code != http.StatusOK {
		t.Fatalf("выданная картинка: код %d", code)
	}
	if code := get(remoteFilePrefix + "0123456789abcdef/x.png"); code != http.StatusNotFound {
		t.Fatalf("чужой токен: код %d", code)
	}
	if code := get(remoteFilePrefix + app.serveFile(secret) + "/secret.txt"); code != http.StatusNotFound {
		t.Fatalf("текст не отдаётся по адресу: код %d", code)
	}
	if code := get("/index.html"); code != http.StatusTeapot {
		t.Fatalf("остальные запросы идут дальше: код %d", code)
	}
}

func TestPreviewSkipsDownloadWhenNotNeeded(t *testing.T) {
	app := NewApp()
	result, err := app.PreviewRemoteFile("192.168.20.22", "admin", "пароль",
		constandstruct.RemoteFile{Name: "setup.exe", FullPath: `C:\Temp\setup.exe`, Size: 10})
	if err != nil || result.Kind != filepreview.KindInfo || result.Note == "" {
		t.Fatalf("неизвестный формат: %+v, %v", result, err)
	}
	result, err = app.PreviewRemoteFile("192.168.20.22", "admin", "пароль",
		constandstruct.RemoteFile{Name: "видео.pdf", FullPath: `C:\Temp\видео.pdf`, Size: 200 << 20})
	if err != nil || result.Kind != filepreview.KindInfo || !strings.Contains(result.Note, "200 МБ") {
		t.Fatalf("большой файл: %+v, %v", result, err)
	}
}

func TestCleanupFetchedRemovesOldCopies(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "192.168.20.22", "2026-11-01 10-00-00.000")
	fresh := filepath.Join(root, "192.168.20.23", "2026-11-30 10-00-00.000")
	for _, dir := range []string{old, fresh} {
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600)
	}
	past := time.Now().Add(-10 * 24 * time.Hour)
	os.Chtimes(old, past, past)
	cleanupFetched(root, fetchedKeepFor)
	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Fatal("старая копия и опустевшая папка компьютера должны удалиться")
	}
	if _, err := os.Stat(filepath.Join(fresh, "a.txt")); err != nil {
		t.Fatal("свежая копия должна остаться")
	}
}
