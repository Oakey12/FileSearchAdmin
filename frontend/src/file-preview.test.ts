// @vitest-environment happy-dom
import { describe, it, expect } from 'vitest'
import { canOpen, extOf, fileMeta, previewView } from './file-preview'
import type { PreviewResult, RemoteFile } from './go'

const result = (fields: Partial<PreviewResult>): PreviewResult =>
  ({ kind: 'info', name: 'a', ext: '', size: 0, ...fields }) as PreviewResult

describe('файлы: помощники', () => {
  it('расширение и запрет открывать программы', () => {
    expect(extOf('Пр.Хуззятова.ниппель.PDF')).toBe('pdf')
    expect(extOf('.env')).toBe('')
    expect(canOpen('отчёт.xlsx')).toBe(true)
    expect(canOpen('run.bat')).toBe(true) // откроется в Блокноте
    expect(canOpen('setup.EXE')).toBe(false)
    expect(canOpen('Ярлык.lnk')).toBe(false)
  })

  it('размер и дата по-русски вместо байтов и ISO', () => {
    const meta = fileMeta({ Size: 65481, LastWriteTimeUTC: '2026-10-21T09:11:31.6281494Z' } as RemoteFile)
    expect(meta).toMatch(/^63,9 КБ · \d{2}\.10\.2026, \d{2}:11$/)
    expect(fileMeta({ Size: 10, LastWriteTimeUTC: '' } as RemoteFile)).toBe('10 байт')
  })
})

describe('файлы: предпросмотр', () => {
  it('картинка и PDF — по адресу', () => {
    const img = previewView(result({ kind: 'image', url: '/remote-file/abc/a.png' }))
    expect(img.querySelector('img')?.getAttribute('src')).toBe('/remote-file/abc/a.png')
    const pdf = previewView(result({ kind: 'pdf', url: '/remote-file/abc/a.pdf' }))
    expect(pdf.querySelector('iframe')?.getAttribute('src')).toBe('/remote-file/abc/a.pdf#view=FitH')
  })

  it('текст выводится как текст, без разметки', () => {
    const view = previewView(result({ kind: 'text', text: '<b>не тег</b>' }))
    expect(view.querySelector('pre')?.textContent).toBe('<b>не тег</b>')
    expect(view.querySelector('b')).toBeNull()
  })

  it('таблица: листы и ячейки', () => {
    const view = previewView(result({
      kind: 'sheet',
      sheets: [
        { name: 'Лист1', rows: [['Имя', 'Сумма'], ['Иванов', '42']] },
        { name: 'Лист2', rows: [] },
      ] as PreviewResult['sheets'],
    }))
    expect(view.querySelectorAll('.segment')).toHaveLength(2)
    expect([...view.querySelectorAll('td')].map((td) => td.textContent)).toEqual(['Имя', 'Сумма', 'Иванов', '42'])
    ;(view.querySelectorAll('.segment')[1] as HTMLButtonElement).click()
    expect(view.querySelector('.paper-empty')?.textContent).toBe('Лист пуст')
  })

  it('без встроенного просмотра — пояснение', () => {
    const view = previewView(result({ note: 'Этот формат не показывается.' }))
    expect(view.textContent).toContain('Этот формат не показывается.')
  })
})
