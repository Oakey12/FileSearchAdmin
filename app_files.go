package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	chromeprofile "filesearch-admin/internal/chromeProfile"
	constandstruct "filesearch-admin/internal/constAndStruct"
	filepreview "filesearch-admin/internal/filePreview"
	nativedialog "filesearch-admin/internal/nativeDialog"
	"filesearch-admin/internal/ops"
)

// remoteFilePrefix — адрес картинок и PDF для предпросмотра:
// /remote-file/<токен>/<имя файла> (имя нужно только просмотрщику PDF).
const remoteFilePrefix = "/remote-file/"

const (
	maxServedFiles = 64
	// fetchedKeepFor — сколько хранить скачанные копии: их могут вставить из
	// буфера обмена не сразу.
	fetchedKeepFor = 3 * 24 * time.Hour
)

// fileStore — скачанные копии файлов, адреса для предпросмотра и открытые на
// правку оригиналы.
type fileStore struct {
	mu        sync.Mutex
	served    map[string]string
	servedIDs []string
	cache     map[string]string
	edits     map[string]*ops.RemoteOfficeSession
	nextEdit  int
}

// RemoteEdit — оригинал, открытый на правку в программе Windows.
type RemoteEdit struct {
	ID         string `json:"id"`
	IP         string `json:"ip"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	BackupPath string `json:"backupPath"`
}

func appDataDir(name string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("не найдена папка данных пользователя: %w", err)
	}
	return filepath.Join(base, "FileSearchAdmin", name), nil
}

func fetchedRoot() (string, error) { return appDataDir("Файлы с компьютеров") }
func backupsRoot() (string, error) { return appDataDir("Резервные копии") }

// stampedDir — новая папка для копии: <корень>\<IP>\<дата время>.
func stampedDir(root, ip string) string {
	return filepath.Join(root, ops.LocalFileName(strings.TrimSpace(ip)), time.Now().Format("2006-01-02 15-04-05.000"))
}

func fetchKey(ip string, file constandstruct.RemoteFile, limit int64) string {
	return strings.Join([]string{
		strings.TrimSpace(ip), strings.ToLower(strings.TrimSpace(file.FullPath)),
		strconv.FormatInt(file.Size, 10), file.LastWriteTimeUTC, strconv.FormatInt(limit, 10),
	}, "|")
}

// fetchFile возвращает локальную копию файла: из кеша, если файл на
// компьютере не менялся, иначе копирует его по SMB.
func (a *App) fetchFile(ip, user, password string, file constandstruct.RemoteFile, limit int64) (string, error) {
	keys := []string{fetchKey(ip, file, 0)}
	if limit > 0 {
		keys = append(keys, fetchKey(ip, file, limit))
	}
	a.files.mu.Lock()
	for _, key := range keys {
		if path, ok := a.files.cache[key]; ok {
			if _, err := os.Stat(path); err == nil {
				a.files.mu.Unlock()
				return path, nil
			}
			delete(a.files.cache, key)
		}
	}
	a.files.mu.Unlock()

	root, err := fetchedRoot()
	if err != nil {
		return "", err
	}
	dest := stampedDir(root, ip)
	path, err := runBlocking(a, func(done func(string, error)) bool {
		return ops.FetchRemoteFile(a.ctx, ip, user, password, file, dest, limit, a.logLine, done)
	})
	if err != nil {
		return "", err
	}
	a.files.mu.Lock()
	if a.files.cache == nil {
		a.files.cache = map[string]string{}
	}
	a.files.cache[keys[len(keys)-1]] = path
	a.files.mu.Unlock()
	return path, nil
}

// PreviewRemoteFile показывает файл с компьютера: текст, документ Word,
// таблицу Excel, картинку или PDF. Файл копируется к администратору по SMB;
// у обычного текста — только начало.
func (a *App) PreviewRemoteFile(ip, user, password string, file constandstruct.RemoteFile) (filepreview.Result, error) {
	if filepreview.KindOf(file.Name) == filepreview.KindInfo {
		return filepreview.Load("", file.Name, file.Size)
	}
	var limit int64
	if filepreview.HeadOnly(file.Name) {
		limit = filepreview.MaxTextSize
	} else if file.Size > filepreview.MaxDownloadSize {
		return filepreview.Info(file.Name, file.Size, fmt.Sprintf(
			"Файл большой (%d МБ), для предпросмотра он не скачивается. Откройте копию или скопируйте его в буфер.",
			file.Size>>20)), nil
	}
	path, err := a.fetchFile(ip, user, password, file, limit)
	if err != nil {
		return filepreview.Result{}, err
	}
	result, err := filepreview.Load(path, file.Name, file.Size)
	if err != nil {
		return result, fmt.Errorf("не удалось показать «%s»: %w", file.Name, err)
	}
	if filepreview.Servable(file.Name) {
		result.URL = remoteFilePrefix + a.serveFile(path) + "/" + url.PathEscape(result.Name)
	}
	return result, nil
}

// OpenRemoteFileCopy копирует файл к администратору и открывает копию.
// Изменения в копии на компьютер пользователя не попадают.
func (a *App) OpenRemoteFileCopy(ip, user, password string, file constandstruct.RemoteFile) (string, error) {
	kind := ops.OpenKindOf(file.Name)
	if kind == ops.OpenBlocked {
		return "", fmt.Errorf("«%s» — программа или ярлык, такие файлы не открываются. Скопируйте его в буфер, если он нужен", file.Name)
	}
	path, err := a.fetchFile(ip, user, password, file, 0)
	if err != nil {
		return "", err
	}
	if kind == ops.OpenWithNotepad {
		err = nativedialog.OpenInNotepad(path)
	} else {
		err = nativedialog.OpenWithDefaultApplication(path)
	}
	if err != nil {
		return "", fmt.Errorf("не удалось открыть копию: %w", err)
	}
	a.logLine(fmt.Sprintf("Файлы: открыта копия «%s» (%s). Изменения в ней на компьютер пользователя не попадут.", file.Name, path))
	return path, nil
}

// CopyRemoteFileToClipboard копирует файл к администратору и кладёт его в
// буфер обмена Windows: дальше Ctrl+V в Проводнике, письме или мессенджере.
func (a *App) CopyRemoteFileToClipboard(ip, user, password string, file constandstruct.RemoteFile) (string, error) {
	path, err := a.fetchFile(ip, user, password, file, 0)
	if err != nil {
		return "", err
	}
	if err := nativedialog.SetClipboardFiles([]string{path}); err != nil {
		return "", err
	}
	a.logLine(fmt.Sprintf("Файлы: «%s» в буфере обмена — вставьте его (Ctrl+V) в папку, письмо или чат.", file.Name))
	return path, nil
}

// EditRemoteOriginal открывает оригинал файла на компьютере пользователя в
// программе Windows (Word, Excel, Paint…, сценарии — в Блокноте). Резервная
// копия сохраняется у администратора. Подключение держится до FinishRemoteEdit.
func (a *App) EditRemoteOriginal(ip, user, password string, file constandstruct.RemoteFile) (RemoteEdit, error) {
	root, err := backupsRoot()
	if err != nil {
		return RemoteEdit{}, err
	}
	backupDir := stampedDir(root, ip)
	session, err := runBlocking(a, func(done func(*ops.RemoteOfficeSession, error)) bool {
		return ops.OpenRemoteOriginal(a.ctx, ip, user, password, file, backupDir, a.logLine, done)
	})
	if err != nil {
		return RemoteEdit{}, err
	}
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	if a.files.edits == nil {
		a.files.edits = map[string]*ops.RemoteOfficeSession{}
	}
	a.files.nextEdit++
	id := strconv.Itoa(a.files.nextEdit)
	a.files.edits[id] = session
	return RemoteEdit{ID: id, IP: strings.TrimSpace(ip), Name: file.Name, Path: session.File.FullPath, BackupPath: session.BackupPath}, nil
}

func (a *App) editSession(id string) (*ops.RemoteOfficeSession, error) {
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	session, ok := a.files.edits[id]
	if !ok {
		return nil, fmt.Errorf("правка уже завершена")
	}
	return session, nil
}

// ReopenRemoteEdit снова открывает оригинал, если программу закрыли.
func (a *App) ReopenRemoteEdit(id string) error {
	session, err := a.editSession(id)
	if err != nil {
		return err
	}
	return session.OpenAgain()
}

// FinishRemoteEdit закрывает подключение к компьютеру после правки. Пока файл
// открыт в программе, Windows не даёт отключиться — тогда приходит ошибка.
func (a *App) FinishRemoteEdit(id string) error {
	session, err := a.editSession(id)
	if err != nil {
		return nil
	}
	if err := session.Close(); err != nil {
		return err
	}
	a.files.mu.Lock()
	delete(a.files.edits, id)
	a.files.mu.Unlock()
	a.logLine(fmt.Sprintf("Правка оригинала: «%s» — правка завершена, подключение закрыто.", session.File.Name))
	return nil
}

// closeRemoteEdits закрывает подключения при выходе из программы.
func (a *App) closeRemoteEdits() {
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	for id, session := range a.files.edits {
		_ = session.Close()
		delete(a.files.edits, id)
	}
}

// DecodeChromeProfile разбирает папку профиля Chrome на компьютере пользователя
// и возвращает понятный отчёт: учётная запись, история, загрузки, закладки,
// сайты с сохранёнными входами (без паролей) и автозаполнение.
func (a *App) DecodeChromeProfile(ip, user, password, folder string) (chromeprofile.Report, error) {
	return runBlocking(a, func(done func(chromeprofile.Report, error)) bool {
		return ops.DecodeRemoteChromeProfile(a.ctx, ip, user, password, folder, a.logLine, done)
	})
}

func (a *App) serveFile(path string) string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	token := hex.EncodeToString(buf)
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	if a.files.served == nil {
		a.files.served = map[string]string{}
	}
	a.files.served[token] = path
	a.files.servedIDs = append(a.files.servedIDs, token)
	if len(a.files.servedIDs) > maxServedFiles {
		delete(a.files.served, a.files.servedIDs[0])
		a.files.servedIDs = a.files.servedIDs[1:]
	}
	return token
}

// fileMiddleware отдаёт картинки и PDF для предпросмотра по токену. Только
// файлы, выданные PreviewRemoteFile; Middleware, а не Handler — так запросы
// не перехватывает сервер разработки Vite.
func (a *App) fileMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, remoteFilePrefix)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		token, _, _ := strings.Cut(rest, "/")
		a.files.mu.Lock()
		path, ok := a.files.served[token]
		a.files.mu.Unlock()
		if !ok || !filepreview.Servable(path) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeFile(w, r, path)
	})
}

// cleanupFetched удаляет старые скачанные копии (папки <IP>\<время>).
func cleanupFetched(root string, keep time.Duration) {
	hosts, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-keep)
	for _, host := range hosts {
		if !host.IsDir() {
			continue
		}
		hostDir := filepath.Join(root, host.Name())
		stamps, _ := os.ReadDir(hostDir)
		for _, stamp := range stamps {
			info, err := stamp.Info()
			if err == nil && stamp.IsDir() && info.ModTime().Before(cutoff) {
				_ = os.RemoveAll(filepath.Join(hostDir, stamp.Name()))
			}
		}
		_ = os.Remove(hostDir) // только если опустела
	}
}
