// @vitest-environment happy-dom
import { describe, it, expect } from 'vitest'
import { CommandOutput } from './command-output'
import type { Server } from './go'

const targets = [
  { name: 'TERM2', ip: '192.168.20.31' },
  { name: 'Term', ip: '192.168.20.30' },
  { name: '192.168.20.23', ip: '192.168.20.23' },
] as Server[]

describe('поле «Вывод»', () => {
  it('блоки в порядке серверов, заполняются по мере ответов', () => {
    const out = new CommandOutput()
    out.start('Google.ps1', targets)
    expect([...out.el.querySelectorAll('.cmd-server')].map((e) => e.textContent))
      .toEqual(['TERM2 · 192.168.20.31', 'Term · 192.168.20.30', '192.168.20.23'])
    expect(out.el.textContent).toContain('ответили 0 из 3, выполняется…')

    out.add({ name: 'Term', ip: '192.168.20.30', status: 'error', output: [], error: 'ошибка запуска: RPC-сервер недоступен' })
    out.add({ name: 'TERM2', ip: '192.168.20.31', status: 'ok', output: ['Chrome 131', '<b>не тег</b>'] })
    const blocks = out.el.querySelectorAll('.cmd-block')
    expect(blocks[0].querySelector('pre')?.textContent).toBe('Chrome 131\n<b>не тег</b>')
    expect(blocks[0].querySelector('b')).toBeNull()
    expect(blocks[1].querySelector('.cmd-error')?.textContent).toContain('RPC-сервер недоступен')
    expect(out.el.textContent).toContain('ответили 2 из 3, с ошибкой 1, выполняется…')

    out.finish()
    expect(blocks[2].textContent).toContain('нет ответа')
    expect(out.el.textContent).toContain('ответили 2 из 3, с ошибкой 1.')
  })

  it('текст для копирования', () => {
    const out = new CommandOutput()
    out.start('Google.ps1', targets.slice(0, 2))
    out.add({ name: 'TERM2', ip: '192.168.20.31', status: 'ok', output: ['строка 1', 'строка 2'] })
    out.add({ name: 'Term', ip: '192.168.20.30', status: 'empty', output: [] })
    expect(out.text()).toBe(
      '=== TERM2 (192.168.20.31) — ✓ выполнено ===\nстрока 1\nстрока 2\n\n' +
      '=== Term (192.168.20.30) — ✓ выполнено, без вывода ===',
    )
  })

  it('очистка и ответ после очистки', () => {
    const out = new CommandOutput()
    out.start('a', targets)
    out.clear()
    expect(out.el.querySelectorAll('.cmd-block')).toHaveLength(0)
    out.add({ name: 'TERM2', ip: '192.168.20.31', status: 'ok', output: ['x'] })
    expect(out.el.querySelectorAll('.cmd-block')).toHaveLength(1)
  })
})
