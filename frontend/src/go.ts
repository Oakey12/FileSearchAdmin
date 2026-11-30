// Единая точка доступа к бэкенду: методы Go и события. Доменные модули
// обращаются сюда, а не к сгенерированным привязкам напрямую.

import * as App from '../wailsjs/go/main/App'
import { EventsOn } from '../wailsjs/runtime/runtime'
import { chromeprofile, constandstruct, filepreview, main } from '../wailsjs/go/models'

// --- Типы данных (из Go) ------------------------------------------------
export type Server = constandstruct.Server
export type EmployeeProcess = constandstruct.EmployeeProcess
export type RemoteUser = constandstruct.RemoteUser
export type InstalledProgram = constandstruct.InstalledProgram
export type RemoteFile = constandstruct.RemoteFile
export type RemoteFolderResult = constandstruct.RemoteFolderResult
export type RemoteTextDocument = constandstruct.RemoteTextDocument
export type RemoteSaveResult = constandstruct.RemoteSaveResult
export type SystemInfo = constandstruct.SystemInfo
export type ApplicationMatch = constandstruct.ApplicationMatch
export type MessageTemplate = constandstruct.MessageTemplate
export type UpdateInfo = main.UpdateInfo
export type RemoteEdit = main.RemoteEdit
export type PreviewResult = filepreview.Result
export type PreviewSheet = filepreview.Sheet
export type ChromeReport = chromeprofile.Report
export type ChromeSection = chromeprofile.Section
export type ChromeField = chromeprofile.Field

// --- Методы бэкенда -----------------------------------------------------
export const Go = App

// --- События бэкенда ----------------------------------------------------
// Каждая подписка возвращает функцию отписки.

export interface OperationStatus {
  running: boolean
}

// safeOn подписывается на событие Wails. Вне Wails (предпросмотр в браузере)
// runtime отсутствует — тогда возвращается пустая отписка, а интерфейс всё
// равно отрисовывается.
function safeOn(event: string, cb: (...data: unknown[]) => void): () => void {
  try {
    return EventsOn(event, cb)
  } catch {
    return () => {}
  }
}

export function onJournalLine(cb: (line: string) => void): () => void {
  return safeOn('journal:line', (line) => cb(line as string))
}

export function onOperationStatus(cb: (status: OperationStatus) => void): () => void {
  return safeOn('operation:status', (status) => cb(status as OperationStatus))
}

export function onEmployees(cb: (list: EmployeeProcess[]) => void): () => void {
  return safeOn('scan:employees', (list) => cb((list as EmployeeProcess[]) ?? []))
}

/** Ответ одного компьютера при проверке программы по списку. Приходит только
 *  событием, поэтому в сгенерированных моделях его нет. */
export interface ApplicationCheck {
  name: string
  ip: string
  status: 'installed' | 'traces' | 'missing' | 'error'
  summary: string
  owners: string[] | null
  matches: ApplicationMatch[] | null
  warnings: string[] | null
  error: string
}

export function onAppCheckResult(cb: (check: ApplicationCheck) => void): () => void {
  return safeOn('appcheck:result', (check) => cb(check as ApplicationCheck))
}

export function onAppCheckDone(cb: () => void): () => void {
  return safeOn('appcheck:done', () => cb())
}

/** Сведения о системе одного компьютера при сборе по списку. Приходит только
 *  событием, поэтому в сгенерированных моделях его нет. */
export interface SystemInfoResult {
  name: string
  ip: string
  info: SystemInfo
  error: string
}

export function onSysInfoResult(cb: (result: SystemInfoResult) => void): () => void {
  return safeOn('sysinfo:result', (result) => cb(result as SystemInfoResult))
}

export function onSysInfoDone(cb: () => void): () => void {
  return safeOn('sysinfo:done', () => cb())
}

/** Итог скрипта на одном сервере для поля «Вывод». Приходит только событием,
 *  поэтому в сгенерированных моделях его нет. */
export interface ScriptResult {
  name: string
  ip: string
  status: 'ok' | 'empty' | 'error'
  output: string[] | null
  error?: string
  truncated?: boolean
}

export function onCommandResult(cb: (result: ScriptResult) => void): () => void {
  return safeOn('command:result', (result) => cb(result as ScriptResult))
}

export function onUpdateAvailable(cb: (info: UpdateInfo) => void): () => void {
  return safeOn('update:available', (info) => cb(info as UpdateInfo))
}

export function onUpdateProgress(cb: (fraction: number) => void): () => void {
  return safeOn('update:progress', (fraction) => cb(fraction as number))
}
