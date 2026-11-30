package ops

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	constandstruct "filesearch-admin/internal/constAndStruct"
	remotefunc "filesearch-admin/internal/remoteFunc"
)

// Итог по каждому серверу приходит в поле «Вывод»: строки вывода, «без вывода»
// или причина сбоя; вывод команды не попадает в файловый журнал.
func TestRunScriptOnTargetsReportsResults(t *testing.T) {
	original := runRemoteScriptWithProgress
	runRemoteScriptWithProgress = func(ctx context.Context, ip, user, password, script string, progress remotefunc.ProgressFunc) ([]string, error) {
		switch ip {
		case "10.0.0.1":
			return []string{"COMMAND_LINE|Chrome 131.0", "COMMAND_LINE|профиль: секрет", "COMMAND_OK"}, nil
		case "10.0.0.2":
			return []string{"COMMAND_OK"}, nil
		case "10.0.0.3":
			return []string{"ERROR|Access denied"}, nil
		}
		return nil, errors.New("RPC-сервер недоступен")
	}
	t.Cleanup(func() { runRemoteScriptWithProgress = original })

	sink, journal := collectJournal()
	var mu sync.Mutex
	results := map[string]ScriptResult{}
	targets := []constandstruct.Server{
		{Name: "TERM2", IP: "10.0.0.1"}, {Name: "Term", IP: "10.0.0.2"},
		{Name: "TERMSRV", IP: "10.0.0.3"}, {Name: "OBMEN1C", IP: "10.0.0.4"},
	}
	if !RunScriptOnTargets(context.Background(), targets, `CORP\admin`, "пароль", "Get-Chrome", "Google.ps1", sink, func(string) {},
		func(r ScriptResult) {
			mu.Lock()
			results[r.Name] = r
			mu.Unlock()
		}) {
		t.Fatal("выполнение не началось")
	}
	WaitForOperations(context.Background())

	names := make([]string, 0, len(results))
	for name := range results {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(results) != 4 {
		t.Fatalf("ждали итоги 4 серверов: %v", names)
	}
	if r := results["TERM2"]; r.Status != ScriptOK || r.IP != "10.0.0.1" || strings.Join(r.Output, "\n") != "Chrome 131.0\nпрофиль: секрет" {
		t.Fatalf("TERM2: %+v", r)
	}
	if r := results["Term"]; r.Status != ScriptNoOutput || len(r.Output) != 0 {
		t.Fatalf("Term: %+v", r)
	}
	if r := results["TERMSRV"]; r.Status != ScriptFailed || !strings.Contains(r.Error, "Access denied") {
		t.Fatalf("TERMSRV: %+v", r)
	}
	if r := results["OBMEN1C"]; r.Status != ScriptFailed || !strings.Contains(r.Error, "RPC-сервер недоступен") {
		t.Fatalf("OBMEN1C: %+v", r)
	}
	if strings.Contains(journal(), "секрет") {
		t.Fatal("вывод команды попал в файловый журнал")
	}
}
