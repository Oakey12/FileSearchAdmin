package main

import (
	"context"
	"sync"

	auxiliaryfunc "filesearch-admin/internal/auxiliaryFunc"
	"filesearch-admin/internal/update"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App — методы, которые вызывает интерфейс.
type App struct {
	ctx    context.Context
	logger *auxiliaryfunc.Logger

	updateMu sync.Mutex
	release  *update.Release

	// sysInfo — ответы последнего сбора «О системе» для выгрузки в Excel.
	sysInfo sysInfoStore

	// files — копии файлов с компьютеров и открытые на правку оригиналы.
	files fileStore

	// onStatus — точка подмены для тестов; в бою nil и статус уходит событием.
	onStatus func(bool)
}

// NewApp создаёт приложение.
func NewApp() *App {
	return &App{}
}

// startup получает контекст Wails и открывает файловый журнал. Строки журнала
// одновременно пишутся в файл (с ротацией) и уходят в интерфейс событием
// "journal:line".
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if path, err := auxiliaryfunc.DefaultLogPath(); err == nil {
		a.logger, _ = auxiliaryfunc.New(path, func(line string) {
			runtime.EventsEmit(a.ctx, "journal:line", line)
		})
	}
	update.CleanupOld()
	if root, err := fetchedRoot(); err == nil {
		go cleanupFetched(root, fetchedKeepFor)
	}
	go a.watchUpdates()
}

// shutdown закрывает журнал при выходе.
func (a *App) shutdown(ctx context.Context) {
	a.closeRemoteEdits()
	if a.logger != nil {
		_ = a.logger.Close()
	}
}

// Version возвращает текущую версию программы.
func (a *App) Version() string {
	return update.CurrentVersion
}

// logLine пишет строку в файловый журнал и в интерфейс.
func (a *App) logLine(line string) {
	if a.logger != nil {
		a.logger.LogLine(line)
		return
	}
	runtime.EventsEmit(a.ctx, "journal:line", line)
}

// outputLine показывает потенциально чувствительный вывод команды только в
// интерфейсе, не записывая его в файловый журнал.
func (a *App) outputLine(line string) {
	if a.logger != nil {
		a.logger.LogUIOnly(line)
		return
	}
	runtime.EventsEmit(a.ctx, "journal:line", line)
}

// emitStatus сообщает интерфейсу, идёт ли сейчас операция.
func (a *App) emitStatus(running bool) {
	if a.onStatus != nil {
		a.onStatus(running)
		return
	}
	runtime.EventsEmit(a.ctx, "operation:status", operationStatus{Running: running})
}

type operationStatus struct {
	Running bool `json:"running"`
}
