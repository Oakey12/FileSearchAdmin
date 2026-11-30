package ops

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	constandstruct "filesearch-admin/internal/constAndStruct"
	nativedialog "filesearch-admin/internal/nativeDialog"
)

var internalStructuredDocumentExtensions = map[string]struct{}{
	".docx": {}, ".xlsx": {},
}

var externalDocumentSessionCount atomic.Int64

// openLocalFile — точка подмены для тестов: открыть файл на этом компьютере.
var openLocalFile = func(path, kind string) error {
	if kind == OpenWithNotepad {
		return nativedialog.OpenInNotepad(path)
	}
	return nativedialog.OpenWithDefaultApplication(path)
}

// RemoteOfficeSession удерживает временное SMB-подключение, пока оригинал
// файла открыт в Word/Excel или другой программе Windows.
type RemoteOfficeSession struct {
	File       constandstruct.RemoteFile
	UNCPath    string
	BackupPath string
	share      interface{ Close() error }
	openKind   string
	mu         sync.Mutex
	closed     bool
}

func CanEditInternalDocument(path string) bool {
	_, ok := internalStructuredDocumentExtensions[strings.ToLower(filepath.Ext(path))]
	return ok
}

// OpenAgain снова открывает оригинал (если программу закрыли раньше времени).
func (session *RemoteOfficeSession) OpenAgain() error {
	if session == nil || session.UNCPath == "" {
		return fmt.Errorf("сеанс правки не создан")
	}
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return fmt.Errorf("подключение к файлу уже закрыто")
	}
	path, kind := session.UNCPath, session.openKind
	session.mu.Unlock()
	return openLocalFile(path, kind)
}

// Close отключает SMB-ресурс. Пока файл открыт в программе, Windows не даёт
// отключиться — тогда возвращается ошибка и сеанс остаётся.
func (session *RemoteOfficeSession) Close() error {
	if session == nil {
		return nil
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return nil
	}
	if session.share != nil {
		if err := session.share.Close(); err != nil {
			return err
		}
	}
	session.closed = true
	externalDocumentSessionCount.Add(-1)
	return nil
}

func HasOpenExternalDocumentSessions() bool {
	return externalDocumentSessionCount.Load() > 0
}

// OpenRemoteInternalDocument создаёт SMB-сеанс для встроенного редактора
// DOCX/XLSX. Постоянная резервная копия не создаётся: редактор сохраняет
// изменения непосредственно в исходный документ.
func OpenRemoteInternalDocument(
	ctx context.Context,
	targetIP, username, password string,
	file constandstruct.RemoteFile,
	logLine func(string),
	onComplete func(*RemoteOfficeSession, error),
) bool {
	targetIP = strings.TrimSpace(targetIP)
	username = strings.TrimSpace(username)
	file.FullPath = filepath.Clean(strings.TrimSpace(file.FullPath))
	if net.ParseIP(targetIP) == nil {
		logLine("Редактор Office: укажите корректный IP-адрес целевого компьютера.")
		return false
	}
	if username == "" || password == "" {
		logLine("Редактор Office: введите логин и пароль администратора целевого компьютера.")
		return false
	}
	if !CanEditInternalDocument(file.FullPath) {
		logLine("Редактор Office: встроенный редактор поддерживает только DOCX и XLSX.")
		return false
	}
	operationBaseCtx, started := beginOperation(ctx, logLine)
	if !started {
		return false
	}
	go func() {
		defer finishOperation()
		operationCtx, cancel := context.WithTimeout(operationBaseCtx, constandstruct.FileOperationTimeout)
		defer cancel()
		logLine(fmt.Sprintf("=== Загрузка документа Office %q на %s ===", file.Name, targetIP))
		share, uncPath, err := connectRemoteShare(operationCtx, targetIP, username, password, file.FullPath)
		var session *RemoteOfficeSession
		if err == nil {
			_, err = verifyRemoteDocumentSnapshot(uncPath, file)
		}
		if err == nil {
			session = &RemoteOfficeSession{File: file, UNCPath: uncPath, share: share}
			externalDocumentSessionCount.Add(1)
			logLine(fmt.Sprintf("Редактор Office: исходный документ %q подключён без создания резервной копии.", file.Name))
		} else if share != nil {
			_ = share.Close()
		}
		if err != nil {
			logLine("Редактор Office: ошибка загрузки: " + err.Error())
		}
		logLine("--- Загрузка документа Office завершена ---")
		if onComplete != nil {
			onComplete(session, err)
		}
	}()
	return true
}

// OpenRemoteOriginal подключает административный SMB-ресурс диска, сверяет
// файл с результатом сканирования, сохраняет резервную копию в backupDir на
// ЭТОМ компьютере (рядом с оригиналом у пользователя ничего не появляется) и
// открывает оригинал программой Windows. Программа сохраняет изменения прямо
// на компьютер пользователя. Подключение держится, пока сеанс не закрыт.
func OpenRemoteOriginal(
	ctx context.Context,
	targetIP, username, password string,
	file constandstruct.RemoteFile,
	backupDir string,
	logLine func(string),
	onComplete func(*RemoteOfficeSession, error),
) bool {
	targetIP, username, cleanedPath, err := validateRemoteFileOperation(targetIP, username, password, file.FullPath, true)
	if err != nil {
		logLine("Правка оригинала: " + err.Error())
		return false
	}
	file.FullPath = cleanedPath
	kind := OpenKindOf(file.Name)
	if kind == OpenBlocked {
		logLine(fmt.Sprintf("Правка оригинала: «%s» — программа или ярлык, такие файлы не открываются.", file.Name))
		return false
	}
	operationBaseCtx, started := beginOperation(ctx, logLine)
	if !started {
		return false
	}
	go func() {
		defer finishOperation()
		operationCtx, cancel := context.WithTimeout(operationBaseCtx, FileFetchTimeout)
		defer cancel()
		logLine(fmt.Sprintf("=== Правка оригинала «%s» на %s ===", file.Name, targetIP))
		session, resultErr := openRemoteOriginal(operationCtx, targetIP, username, password, file, backupDir, kind)
		if resultErr != nil {
			logLine("Правка оригинала: ошибка — " + resultErr.Error())
		} else {
			program := "программе по умолчанию"
			if kind == OpenWithNotepad {
				program = "Блокноте"
			}
			logLine(fmt.Sprintf("Правка оригинала: «%s» открыт в %s прямо с компьютера %s. Сохраняйте как обычно (Ctrl+S).", file.Name, program, targetIP))
			logLine("Правка оригинала: резервная копия до правки — " + session.BackupPath)
		}
		if onComplete != nil {
			onComplete(session, resultErr)
		}
	}()
	return true
}

func openRemoteOriginal(
	ctx context.Context,
	targetIP, username, password string,
	file constandstruct.RemoteFile,
	backupDir, kind string,
) (*RemoteOfficeSession, error) {
	share, uncPath, err := connectRemoteShare(ctx, targetIP, username, password, file.FullPath)
	if err != nil {
		return nil, err
	}
	backupPath, err := prepareRemoteDocumentBackup(ctx, uncPath, file, backupDir)
	if err != nil {
		_ = share.Close()
		return nil, err
	}
	if err := openLocalFile(uncPath, kind); err != nil {
		_ = share.Close()
		return nil, err
	}
	externalDocumentSessionCount.Add(1)
	return &RemoteOfficeSession{File: file, UNCPath: uncPath, BackupPath: backupPath, share: share, openKind: kind}, nil
}

// prepareRemoteDocumentBackup копирует оригинал в backupDir и проверяет, что
// он не менялся ни до, ни во время копирования.
func prepareRemoteDocumentBackup(
	ctx context.Context,
	uncPath string,
	file constandstruct.RemoteFile,
	backupDir string,
) (string, error) {
	before, err := verifyRemoteDocumentSnapshot(uncPath, file)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("не удалось создать папку резервных копий: %w", err)
	}
	backupPath := filepath.Join(backupDir, LocalFileName(file.Name))
	_ = os.Remove(backupPath)
	if err := copyFileWithContext(ctx, uncPath, backupPath, 0); err != nil {
		return "", fmt.Errorf("не удалось создать резервную копию: %w", err)
	}
	after, err := os.Stat(uncPath)
	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		_ = os.Remove(backupPath)
		return "", fmt.Errorf("файл изменился во время резервного копирования; повторите операцию")
	}
	return backupPath, nil
}

func verifyRemoteDocumentSnapshot(uncPath string, file constandstruct.RemoteFile) (os.FileInfo, error) {
	info, err := os.Stat(uncPath)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать файл: %w", err)
	}
	if info.IsDir() || info.Size() != file.Size {
		return nil, fmt.Errorf("файл изменился после сканирования; просканируйте папку повторно")
	}
	if expectedTime, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(file.LastWriteTimeUTC)); parseErr == nil {
		difference := info.ModTime().UTC().Sub(expectedTime.UTC())
		if difference < 0 {
			difference = -difference
		}
		if difference > 2*time.Second {
			return nil, fmt.Errorf("время изменения файла не совпадает с результатом сканирования; повторите сканирование")
		}
	}
	return info, nil
}

// copyFileWithContext копирует файл; limit > 0 — только первые limit байт.
func copyFileWithContext(ctx context.Context, sourcePath, destinationPath string, limit int64) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	var reader io.Reader = source
	if limit > 0 {
		reader = io.LimitReader(source, limit)
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	completed := false
	defer func() {
		_ = destination.Close()
		if !completed {
			_ = os.Remove(destinationPath)
		}
	}()
	buffer := make([]byte, 1024*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		count, readErr := reader.Read(buffer)
		if count > 0 {
			if _, writeErr := destination.Write(buffer[:count]); writeErr != nil {
				return writeErr
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := destination.Close(); err != nil {
		return err
	}
	completed = true
	return nil
}
