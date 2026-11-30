// Предпросмотр файла с компьютера и помощники списка файлов. Без обращений
// к окну при загрузке модуля — поэтому отдельно от cat-files.

import type { PreviewResult, PreviewSheet, RemoteFile } from './go'
import { el } from './dom'
import { formatDate, formatSize } from './format'

/** Программы и ярлыки не открываются (ни копия, ни оригинал). */
const BLOCKED = new Set([
  'appref-ms', 'application', 'chm', 'com', 'cpl', 'diagcab', 'dll', 'drv', 'exe', 'gadget', 'img', 'inf', 'iso',
  'jar', 'library-ms', 'lnk', 'msc', 'msi', 'msp', 'mst', 'ocx', 'pif', 'scf', 'scr', 'sct', 'settingcontent-ms',
  'sys', 'url', 'vhd', 'vhdx', 'ws', 'xll',
])

export function extOf(name: string): string {
  const dot = name.lastIndexOf('.')
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : ''
}

/** Можно ли открыть файл на компьютере администратора (копию или оригинал). */
export function canOpen(name: string): boolean {
  return !BLOCKED.has(extOf(name))
}

/** «64 КБ · 21.10.2026, 12:11» вместо байтов и времени ISO. */
export function fileMeta(file: RemoteFile): string {
  const time = Date.parse(file.LastWriteTimeUTC)
  return Number.isNaN(time) ? formatSize(file.Size) : `${formatSize(file.Size)} · ${formatDate(time)}`
}

/** Содержимое предпросмотра по виду файла. */
export function previewView(result: PreviewResult): HTMLElement {
  switch (result.kind) {
    case 'image': {
      const view = el('div', { class: 'qs-view qs-image' })
      const img = el('img', { alt: result.name, decoding: 'async' }) as HTMLImageElement
      img.src = result.url ?? ''
      view.append(img)
      return view
    }
    case 'pdf': {
      // Встроенный просмотрщик PDF из WebView2 (Edge).
      const view = el('div', { class: 'qs-view qs-pdf' })
      const frame = el('iframe', { title: result.name }) as HTMLIFrameElement
      frame.src = `${result.url ?? ''}#view=FitH`
      view.append(frame)
      return view
    }
    case 'text': {
      const view = el('div', { class: 'qs-view qs-paper' })
      view.append(el('pre', { class: result.document ? 'paper-text paper-doc' : 'paper-text', text: result.text ?? '' }))
      return view
    }
    case 'sheet':
      return sheetsView(result.sheets ?? [])
    default: {
      const view = el('div', { class: 'qs-view qs-message' })
      view.append(el('p', { class: 'qs-dim', text: result.note || 'Предпросмотр недоступен.' }))
      return view
    }
  }
}

function sheetsView(sheets: PreviewSheet[]): HTMLElement {
  const view = el('div', { class: 'qs-view qs-sheet' })
  const tabs = el('div', { class: 'segmented', role: 'tablist' })
  const table = el('div', { class: 'qs-paper sheet-scroll' })
  const show = (index: number) => {
    tabs.querySelectorAll('button').forEach((b, i) => b.setAttribute('aria-selected', String(i === index)))
    const sheet = sheets[index]
    if (!sheet.rows?.length) {
      table.replaceChildren(el('p', { class: 'paper-empty', text: 'Лист пуст' }))
      return
    }
    const body = el('tbody')
    for (const row of sheet.rows) body.append(el('tr', {}, row.map((cell) => el('td', { text: cell, title: cell }))))
    const note = sheet.truncated ? [el('p', { class: 'paper-empty', text: 'Показаны первые 500 строк и 50 столбцов.' })] : []
    table.replaceChildren(el('table', { class: 'sheet-table' }, [body]), ...note)
  }
  sheets.forEach((sheet, i) => {
    const b = el('button', { class: 'segment', type: 'button', role: 'tab', text: sheet.name })
    b.addEventListener('click', () => show(i))
    tabs.append(b)
  })
  if (sheets.length > 1) view.append(tabs)
  view.append(table)
  if (sheets.length) show(0)
  return view
}
