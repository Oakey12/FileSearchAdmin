package ops

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	chromeprofile "filesearch-admin/internal/chromeProfile"
)

// DecodeRemoteChromeProfile копирует файлы профиля Chrome с компьютера
// пользователя (по SMB, \\IP\C$) во временную папку у администратора, разбирает
// их и возвращает понятный отчёт: учётная запись, история, загрузки, закладки,
// сохранённые входы (сайт и логин, без паролей) и автозаполнение. Копии после
// разбора удаляются.
func DecodeRemoteChromeProfile(
	ctx context.Context,
	targetIP, username, password, profileDir string,
	logLine func(string),
	onComplete func(chromeprofile.Report, error),
) bool {
	targetIP = strings.TrimSpace(targetIP)
	username = strings.TrimSpace(username)
	profileDir = strings.TrimSpace(profileDir)
	if net.ParseIP(targetIP) == nil {
		logLine("Профиль Chrome: укажите корректный IP-адрес целевого компьютера.")
		return false
	}
	if username == "" || password == "" {
		logLine("Профиль Chrome: введите логин и пароль администратора целевого компьютера.")
		return false
	}
	if profileDir == "" || !filepath.IsAbs(profileDir) {
		logLine("Профиль Chrome: укажите путь к папке профиля, например C:\\Users\\user\\AppData\\Local\\Google\\Chrome\\User Data\\Default.")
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
		logLine(fmt.Sprintf("=== Разбор профиля Chrome %q на %s ===", profileDir, targetIP))
		report, err := decodeRemoteChromeProfile(operationCtx, targetIP, username, password, profileDir)
		if err != nil {
			logLine("Профиль Chrome: ошибка — " + err.Error())
		} else {
			logLine(fmt.Sprintf("Профиль Chrome: разобрано разделов: %d; записей об учётной записи: %d.", len(report.Sections), len(report.Profile)))
			for _, note := range report.Notes {
				logLine("Профиль Chrome: " + note)
			}
			logLine("Профиль Chrome: пароли, cookie и номера карт зашифрованы ключом Windows и не читаются.")
		}
		logLine("--- Разбор профиля Chrome завершён ---")
		if onComplete != nil {
			onComplete(report, err)
		}
	}()
	return true
}

func decodeRemoteChromeProfile(
	ctx context.Context,
	targetIP, username, password, profileDir string,
) (chromeprofile.Report, error) {
	// Подключаемся к любому файлу внутри папки, чтобы получить UNC-путь к диску.
	probe := filepath.Join(profileDir, "Preferences")
	share, uncProbe, err := connectRemoteShare(ctx, targetIP, username, password, probe)
	if err != nil {
		return chromeprofile.Report{}, err
	}
	defer func() { _ = share.Close() }()
	uncDir := filepath.Dir(uncProbe)

	if info, err := os.Stat(uncDir); err != nil || !info.IsDir() {
		return chromeprofile.Report{}, fmt.Errorf("папка профиля недоступна по пути %s", profileDir)
	}

	localDir, err := os.MkdirTemp("", "chrome-profile-*")
	if err != nil {
		return chromeprofile.Report{}, fmt.Errorf("не удалось создать временную папку: %w", err)
	}
	defer os.RemoveAll(localDir) // копии профиля не хранятся

	copied := 0
	for _, name := range chromeprofile.KnownFiles {
		src := filepath.Join(uncDir, name)
		if info, statErr := os.Stat(src); statErr != nil || info.IsDir() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return chromeprofile.Report{}, err
		}
		if err := copyFileWithContext(ctx, src, filepath.Join(localDir, name), 0); err != nil {
			return chromeprofile.Report{}, fmt.Errorf("не удалось скопировать %s: %w", name, err)
		}
		copied++
	}
	if copied == 0 {
		return chromeprofile.Report{}, fmt.Errorf("в папке %s нет файлов профиля Chrome (Preferences, History, …)", profileDir)
	}
	return chromeprofile.Decode(localDir), nil
}
