// Отчёт разбора профиля Chrome: сводка об учётной записи и таблицы (история,
// загрузки, закладки, входы, автозаполнение). Пароли и карты не показываются —
// их не возвращает и бэкенд.

import type { ChromeReport, ChromeSection } from './go'
import { el } from './dom'
import { plural } from './format'

/** Похож ли список файлов папки на профиль Chrome: есть Preferences и хотя бы
 *  одна знакомая база. */
export function isChromeProfile(names: string[]): boolean {
  const set = new Set(names)
  return set.has('Preferences') && ['History', 'Bookmarks', 'Login Data', 'Web Data'].some((n) => set.has(n))
}

/** Число записей словами: «записей: 1203» / «показаны первые 1000 из 5000». */
function sectionCount(section: ChromeSection): string {
  const shown = section.rows?.length ?? 0
  const total = section.total || shown
  if (total > shown) {
    return `показаны первые ${shown} из ${total}`
  }
  return `${total} ${plural(total, 'запись', 'записи', 'записей')}`
}

/** Таблица одного раздела с заголовком, счётчиком и пояснением. */
function sectionView(section: ChromeSection): HTMLElement {
  const block = el('section', { class: 'chrome-section' })
  block.append(el('h3', {}, [
    document.createTextNode(section.title + ' '),
    el('span', { class: 'chrome-count', text: sectionCount(section) }),
  ]))
  if (section.note) block.append(el('p', { class: 'hint', text: section.note }))
  const rows = section.rows ?? []
  if (rows.length === 0) {
    if (!section.note) block.append(el('p', { class: 'hint', text: 'Нет записей.' }))
    return block
  }
  const head = el('tr', {}, (section.columns ?? []).map((name) => el('th', { text: name })))
  const body = rows.map((row) => el('tr', {}, row.map((cell) => el('td', { text: cell, title: cell }))))
  const table = el('table', { class: 'chrome-table' }, [el('thead', {}, [head]), el('tbody', {}, body)])
  block.append(el('div', { class: 'chrome-scroll' }, [table]))
  return block
}

/** Весь отчёт: сводка профиля, разделы, замечания. */
export function chromeReportView(report: ChromeReport): HTMLElement {
  const root = el('div', { class: 'chrome-report' })
  const fields = report.profile ?? []
  if (fields.length) {
    const dl = el('dl', { class: 'chrome-fields' })
    for (const field of fields) {
      dl.append(el('dt', { text: field.name }), el('dd', { text: field.value }))
    }
    root.append(dl)
  }
  for (const section of report.sections ?? []) root.append(sectionView(section))
  const notes = report.notes ?? []
  if (notes.length) {
    root.append(el('div', { class: 'chrome-notes' }, notes.map((note) => el('p', { class: 'hint', text: note }))))
  }
  if (!fields.length && !(report.sections ?? []).length) {
    root.append(el('p', { class: 'hint', text: 'В папке не нашлось данных профиля Chrome.' }))
  }
  return root
}

/** Отчёт текстом для копирования. */
export function chromeReportText(report: ChromeReport): string {
  const parts: string[] = []
  for (const field of report.profile ?? []) parts.push(`${field.name}: ${field.value}`)
  for (const section of report.sections ?? []) {
    parts.push('', `=== ${section.title} (${sectionCount(section)}) ===`)
    if (section.note) parts.push(section.note)
    parts.push((section.columns ?? []).join('\t'))
    for (const row of section.rows ?? []) parts.push(row.join('\t'))
  }
  if ((report.notes ?? []).length) {
    parts.push('', ...(report.notes ?? []))
  }
  return parts.join('\n')
}
