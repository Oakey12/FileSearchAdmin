package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chromeprofile "filesearch-admin/internal/chromeProfile"
	remotefunc "filesearch-admin/internal/remoteFunc"
)

func TestDecodeRemoteChromeProfile(t *testing.T) {
	// «Папка профиля на компьютере пользователя» — локальный временный каталог,
	// к которому connectRemoteShare возвращает прямой путь.
	remoteDir := t.TempDir()
	os.WriteFile(filepath.Join(remoteDir, "Preferences"),
		[]byte(`{"profile":{"name":"Иван"},"account_info":[{"email":"ivanov@corp.ru"}]}`), 0o600)
	os.WriteFile(filepath.Join(remoteDir, "Bookmarks"),
		[]byte(`{"roots":{"bookmark_bar":{"type":"folder","children":[{"type":"url","name":"1С","url":"https://1c.ru"}]}}}`), 0o600)

	var connectedTo string
	original := connectRemoteShare
	connectRemoteShare = func(ctx context.Context, target, user, password, remotePath string) (*remotefunc.RemoteShare, string, error) {
		// В бою путь переводится в UNC; в тесте — в локальную «папку профиля».
		connectedTo = remotePath
		return nil, filepath.Join(remoteDir, filepath.Base(remotePath)), nil
	}
	t.Cleanup(func() { connectRemoteShare = original })

	sink, journal := collectJournal()
	done := make(chan chromeprofile.Report, 1)
	profileDir := `C:\Users\4104\AppData\Local\Google\Chrome\User Data\Default`
	if !DecodeRemoteChromeProfile(context.Background(), "192.168.20.30", `CORP\admin`, "пароль", profileDir, sink,
		func(report chromeprofile.Report, err error) {
			if err != nil {
				t.Errorf("ошибка: %v", err)
			}
			done <- report
		}) {
		t.Fatalf("разбор не запустился:\n%s", journal())
	}
	report := <-done
	WaitForOperations(context.Background())

	if connectedTo != filepath.Join(profileDir, "Preferences") {
		t.Fatalf("подключились не к тому пути: %q", connectedTo)
	}
	var names []string
	for _, f := range report.Profile {
		names = append(names, f.Value)
	}
	if strings.Join(names, ";") == "" || report.Profile[0].Value != "Иван" {
		t.Fatalf("сводка профиля: %+v", report.Profile)
	}
	if len(report.Sections) != 1 || report.Sections[0].Title != "Закладки" || report.Sections[0].Rows[0][2] != "https://1c.ru" {
		t.Fatalf("разделы: %+v", report.Sections)
	}
	text := journal()
	for _, want := range []string{"Разбор профиля Chrome", "не читаются"} {
		if !strings.Contains(text, want) {
			t.Fatalf("журнал без %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "пароль") && !strings.Contains(text, "пароли") {
		t.Fatalf("пароль мог попасть в журнал:\n%s", text)
	}
}

func TestDecodeRemoteChromeProfileRejectsBadInput(t *testing.T) {
	sink, _ := collectJournal()
	if DecodeRemoteChromeProfile(context.Background(), "not-an-ip", "admin", "x", `C:\Chrome`, sink, nil) {
		t.Fatal("некорректный IP должен отклоняться")
	}
	if DecodeRemoteChromeProfile(context.Background(), "10.0.0.1", "admin", "x", "relative\\path", sink, nil) {
		t.Fatal("относительный путь должен отклоняться")
	}
}
