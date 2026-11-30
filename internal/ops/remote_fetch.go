package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	constandstruct "filesearch-admin/internal/constAndStruct"
	remotefunc "filesearch-admin/internal/remoteFunc"
)

// FileFetchTimeout — сколько ждать копирования одного файла с компьютера.
// Больше обычной файловой операции: по сети копируются и сотни мегабайт.
const FileFetchTimeout = 15 * time.Minute

// connectRemoteShare — точка подмены для тестов.
var connectRemoteShare = remotefunc.ConnectRemoteFileShare

// Как открыть файл на этом компьютере.
const (
	OpenWithApp     = "app"     // программой по умолчанию
	OpenWithNotepad = "notepad" // сценарий: двойной щелчок его бы запустил
	OpenBlocked     = "blocked" // программа или ярлык: не открываем вовсе
)

var scriptExtensions = map[string]struct{}{
	".bat": {}, ".cmd": {}, ".hta": {}, ".js": {}, ".jse": {}, ".ps1": {}, ".psd1": {},
	".psm1": {}, ".py": {}, ".reg": {}, ".sh": {}, ".vbe": {}, ".vbs": {}, ".wsf": {}, ".wsh": {},
}

var blockedExtensions = map[string]struct{}{
	".appref-ms": {}, ".application": {}, ".chm": {}, ".com": {}, ".cpl": {}, ".diagcab": {},
	".dll": {}, ".drv": {}, ".exe": {}, ".gadget": {}, ".img": {}, ".inf": {}, ".iso": {},
	".jar": {}, ".library-ms": {}, ".lnk": {}, ".msc": {}, ".msi": {}, ".msp": {}, ".mst": {},
	".ocx": {}, ".pif": {}, ".scf": {}, ".scr": {}, ".sct": {}, ".settingcontent-ms": {},
	".sys": {}, ".url": {}, ".vhd": {}, ".vhdx": {}, ".ws": {}, ".xll": {},
}

// OpenKindOf — как открыть файл с таким именем: программой, Блокнотом или никак.
func OpenKindOf(name string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	if _, ok := blockedExtensions[ext]; ok {
		return OpenBlocked
	}
	if _, ok := scriptExtensions[ext]; ok {
		return OpenWithNotepad
	}
	return OpenWithApp
}

// LocalFileName — имя для копии файла на этом компьютере: без пути и без
// символов, недопустимых в именах Windows.
func LocalFileName(name string) string {
	name = strings.TrimSpace(name)
	if cut := strings.LastIndexAny(name, `\/`); cut >= 0 {
		name = name[cut+1:]
	}
	var out strings.Builder
	for _, char := range name {
		if char < 32 || strings.ContainsRune(`<>:"/\|?*`, char) {
			out.WriteRune('_')
			continue
		}
		out.WriteRune(char)
	}
	result := strings.TrimRight(out.String(), ". ")
	if result == "" || result == "." || result == ".." {
		return "файл"
	}
	return result
}

// FetchRemoteFile копирует файл с компьютера по SMB (административный ресурс
// диска, \\IP\C$) в папку destDir на этом компьютере. limit > 0 — скопировать
// только начало файла (для предпросмотра текста). Перед копированием размер и
// время изменения сверяются с результатом сканирования.
func FetchRemoteFile(
	ctx context.Context,
	targetIP, username, password string,
	file constandstruct.RemoteFile,
	destDir string,
	limit int64,
	logLine func(string),
	onComplete func(string, error),
) bool {
	targetIP, username, cleanedPath, err := validateRemoteFileOperation(targetIP, username, password, file.FullPath, true)
	if err != nil {
		logLine("Файлы: " + err.Error())
		return false
	}
	file.FullPath = cleanedPath
	if strings.TrimSpace(destDir) == "" {
		logLine("Файлы: не задана папка для копии файла.")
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
		started := time.Now()
		localPath, fetchErr := fetchRemoteFile(operationCtx, targetIP, username, password, file, destDir, limit)
		switch {
		case fetchErr != nil && operationCtx.Err() != nil:
			fetchErr = fmt.Errorf("копирование прервано: %w", context.Cause(operationCtx))
			logLine(fmt.Sprintf("Файлы: «%s» с %s не скопирован — %v", file.Name, targetIP, fetchErr))
		case fetchErr != nil:
			logLine(fmt.Sprintf("Файлы: «%s» с %s не скопирован — %v", file.Name, targetIP, fetchErr))
		case limit > 0 && file.Size > limit:
			logLine(fmt.Sprintf("Файлы: загружено начало «%s» с %s для предпросмотра (%s из %s).",
				file.Name, targetIP, formatBytes(limit), formatBytes(file.Size)))
		default:
			logLine(fmt.Sprintf("Файлы: «%s» скопирован с %s (%s за %s).",
				file.Name, targetIP, formatBytes(file.Size), time.Since(started).Round(100*time.Millisecond)))
		}
		if onComplete != nil {
			onComplete(localPath, fetchErr)
		}
	}()
	return true
}

func fetchRemoteFile(
	ctx context.Context,
	targetIP, username, password string,
	file constandstruct.RemoteFile,
	destDir string,
	limit int64,
) (string, error) {
	share, uncPath, err := connectRemoteShare(ctx, targetIP, username, password, file.FullPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = share.Close() }()
	if _, err := verifyRemoteDocumentSnapshot(uncPath, file); err != nil {
		return "", err
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", fmt.Errorf("не удалось создать папку для копии: %w", err)
	}
	localPath := filepath.Join(destDir, LocalFileName(file.Name))
	_ = os.Remove(localPath) // копия от прошлой попытки
	if err := copyFileWithContext(ctx, uncPath, localPath, limit); err != nil {
		return "", fmt.Errorf("ошибка копирования: %w", err)
	}
	return localPath, nil
}

func formatBytes(size int64) string {
	return strings.Replace(formatBytesDot(size), ".", ",", 1)
}

func formatBytesDot(size int64) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%d Б", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f КБ", float64(size)/1024)
	case size < 1024*1024*1024:
		return fmt.Sprintf("%.1f МБ", float64(size)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f ГБ", float64(size)/(1024*1024*1024))
	}
}
