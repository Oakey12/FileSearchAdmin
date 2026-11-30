// Поле «Вывод» в «Командах»: что вернул скрипт на каждом сервере. Блоки идут
// в порядке выбранных серверов и заполняются по мере ответов.

import type { ScriptResult, Server } from './go'
import { clear, el } from './dom'

interface Block {
  name: string
  ip: string
  root: HTMLElement
  state: HTMLElement
  body: HTMLElement
  result: ScriptResult | null
}

const STATE_TEXT: Record<ScriptResult['status'], string> = {
  ok: '✓ выполнено',
  empty: '✓ выполнено, без вывода',
  error: '✗ ошибка',
}

export class CommandOutput {
  readonly el: HTMLElement
  private summary: HTMLElement
  private list: HTMLElement
  private blocks: Block[] = []
  private script = ''
  private running = false

  constructor() {
    this.summary = el('p', { class: 'hint', text: 'Здесь появится вывод скрипта после выполнения.' })
    this.list = el('div', { class: 'cmd-output' })
    this.el = el('div', {}, [this.summary, this.list])
  }

  get hasResults(): boolean {
    return this.blocks.some((b) => b.result)
  }

  /** Новый запуск: по блоку на каждый сервер, пока «выполняется…». */
  start(scriptName: string, targets: Server[]): void {
    this.script = scriptName
    this.running = true
    clear(this.list)
    this.blocks = targets.map((target) => this.makeBlock(target.name || target.ip, target.ip))
    this.updateSummary()
  }

  /** Ответ одного сервера. */
  add(result: ScriptResult): void {
    let block = this.blocks.find((b) => !b.result && b.ip === result.ip && b.name === result.name)
      ?? this.blocks.find((b) => !b.result && b.ip === result.ip)
    if (!block) {
      // Ответ без заготовки (поле очистили во время выполнения) — в конец.
      block = this.makeBlock(result.name || result.ip, result.ip)
      this.blocks.push(block)
    }
    block.result = result
    block.state.className = `cmd-state ${result.status}`
    block.state.textContent = STATE_TEXT[result.status] ?? result.status
    clear(block.body)
    const lines = result.output ?? []
    if (result.status === 'error') {
      block.body.append(el('p', { class: 'cmd-error', text: result.error || 'Скрипт не выполнен.' }))
    } else if (lines.length === 0) {
      block.body.append(el('p', { class: 'hint', text: 'Скрипт выполнен, текстового вывода нет.' }))
    }
    if (lines.length) block.body.append(el('pre', { class: 'cmd-text', text: lines.join('\n') }))
    if (result.truncated) block.body.append(el('p', { class: 'hint', text: 'Вывод обрезан: показано начало.' }))
    this.updateSummary()
  }

  /** Операция закончилась: серверы без ответа отмечаются отдельно. */
  finish(): void {
    if (!this.running) return
    this.running = false
    for (const block of this.blocks) {
      if (block.result) continue
      block.state.className = 'cmd-state error'
      block.state.textContent = '— нет ответа'
      block.body.append(el('p', { class: 'hint', text: 'Сервер не ответил: выполнение остановлено или прервано.' }))
    }
    this.updateSummary()
  }

  clear(): void {
    this.blocks = []
    this.running = false
    clear(this.list)
    this.summary.textContent = 'Здесь появится вывод скрипта после выполнения.'
  }

  /** Весь вывод текстом — для копирования. */
  text(): string {
    return this.blocks
      .map((b) => {
        const head = `=== ${b.name === b.ip ? b.ip : `${b.name} (${b.ip})`} — ${b.state.textContent} ===`
        const r = b.result
        const body = r ? [...(r.status === 'error' ? [r.error ?? ''] : []), ...(r.output ?? [])] : []
        return [head, ...body].join('\n')
      })
      .join('\n\n')
  }

  private makeBlock(name: string, ip: string): Block {
    const state = el('span', { class: 'cmd-state running', text: 'выполняется…' })
    const body = el('div', {})
    const root = el('section', { class: 'cmd-block' }, [
      el('header', { class: 'cmd-head' }, [
        el('span', { class: 'cmd-server', text: name === ip ? name : `${name} · ${ip}` }),
        state,
      ]),
      body,
    ])
    this.list.append(root)
    return { name, ip, root, state, body, result: null }
  }

  private updateSummary(): void {
    const done = this.blocks.filter((b) => b.result)
    const failed = done.filter((b) => b.result!.status === 'error').length
    const total = this.blocks.length
    const parts = [`Скрипт «${this.script}»: ответили ${done.length} из ${total}`]
    if (failed) parts.push(`с ошибкой ${failed}`)
    if (this.running && done.length < total) parts.push('выполняется…')
    this.summary.textContent = parts.join(', ') + '.'
  }
}
