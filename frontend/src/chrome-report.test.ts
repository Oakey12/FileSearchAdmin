// @vitest-environment happy-dom
import { describe, it, expect } from 'vitest'
import { chromeReportText, chromeReportView, isChromeProfile } from './chrome-report'
import type { ChromeReport } from './go'

const report: ChromeReport = {
  profile: [
    { name: 'Имя профиля', value: 'Иван' },
    { name: 'Учётная запись Google', value: 'Иван Иванов — ivanov@corp.ru' },
  ],
  sections: [
    {
      title: 'История посещений',
      columns: ['Сайт', 'Заголовок', 'Посещений', 'Последний раз'],
      rows: [['https://ya.ru', 'Яндекс', '12', '20.11.2026 13:00']],
      total: 4200,
    },
    {
      title: 'Сайты с сохранёнными входами',
      columns: ['Сайт', 'Логин', 'Входов', 'Сохранён'],
      rows: [['https://corp.ru/', 'ivanov', '5', '01.10.2026 09:00']],
      total: 1,
      note: 'Пароли зашифрованы ключом учётной записи Windows и не показываются.',
    },
  ],
  notes: ['База Web Data не найдена — автозаполнение недоступно.'],
} as unknown as ChromeReport

describe('отчёт профиля Chrome', () => {
  it('распознаёт папку профиля', () => {
    expect(isChromeProfile(['Preferences', 'History', 'Login Data'])).toBe(true)
    expect(isChromeProfile(['Preferences'])).toBe(false)
    expect(isChromeProfile(['отчёт.xlsx', 'фото.jpg'])).toBe(false)
  })

  it('сводка, таблицы, счётчики и примечания', () => {
    const view = chromeReportView(report)
    expect(view.querySelector('.chrome-fields dd')?.textContent).toBe('Иван')
    const sections = view.querySelectorAll('.chrome-section')
    expect(sections).toHaveLength(2)
    expect(sections[0].querySelector('.chrome-count')?.textContent).toBe('показаны первые 1 из 4200')
    expect(sections[0].querySelector('tbody td')?.textContent).toBe('https://ya.ru')
    expect(sections[1].textContent).toContain('Пароли зашифрованы')
    expect(view.querySelector('.chrome-notes')?.textContent).toContain('Web Data не найдена')
  })

  it('отчёт текстом, без паролей', () => {
    const text = chromeReportText(report)
    expect(text).toContain('Имя профиля: Иван')
    expect(text).toContain('=== История посещений (показаны первые 1 из 4200) ===')
    expect(text).toContain('https://corp.ru/\tivanov')
    expect(text.toLowerCase()).not.toContain('password')
  })

  it('пустой отчёт — понятная заглушка', () => {
    const empty = chromeReportView({ profile: [], sections: [], notes: [] } as unknown as ChromeReport)
    expect(empty.textContent).toContain('не нашлось данных профиля Chrome')
  })
})
