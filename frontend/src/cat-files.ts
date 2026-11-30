// Категория «Файлы»: папка на компьютере пользователя — предпросмотр файла,
// копия себе (открыть или в буфер обмена), правка оригинала и удаление.

import { Go, type PreviewResult, type RemoteEdit, type RemoteFile, type RemoteTextDocument } from './go'
import { clear, el } from './dom'
import { confirmAction } from './confirm'
import { toast } from './toast'
import { canOpen, extOf, fileMeta, previewView } from './file-preview'
import { chromeReportText, chromeReportView, isChromeProfile } from './chrome-report'
import { categoryHeader, card, actions, button } from './ui'
import type { Creds } from './creds'
import type { ChromeReport } from './go'

/** Встроенный редактор текста читает файл через WMI — не больше 192 КБ. */
const MAX_INLINE_TEXT = 192 * 1024

export class FilesPanel {
  private files: RemoteFile[] = []
  private selected: RemoteFile | null = null
  /** Компьютер, папку которого показывает список: действия идут туда же,
   *  даже если в карточке подключения потом выбрали другой сервер. */
  private ip = ''
  private folder = ''
  private pathInput!: HTMLInputElement
  private listEl!: HTMLElement
  private fileButtons: HTMLButtonElement[] = []
  private previewBtn!: HTMLButtonElement
  private openBtn!: HTMLButtonElement
  private clipBtn!: HTMLButtonElement
  private editBtn!: HTMLButtonElement
  private deleteBtn!: HTMLButtonElement
  private profileBtn!: HTMLButtonElement
  private editsHost!: HTMLElement
  private previewHost!: HTMLElement
  private editorHost!: HTMLElement
  private profileHost!: HTMLElement

  constructor(private root: HTMLElement, private creds: Creds) {
    this.build()
  }

  private build(): void {
    this.root.append(categoryHeader('i-file', 'Файлы',
      'Папка на компьютере пользователя: предпросмотр, копия себе, правка оригинала и удаление.'))
    const panel = card('Файлы в папке')
    this.pathInput = el('input', { class: 'inp', type: 'text', placeholder: 'Путь к папке, например C:\\Users\\user\\Desktop', spellcheck: false }) as HTMLInputElement
    this.pathInput.addEventListener('keydown', (event) => {
      if (event.key === 'Enter') void this.scan(this.pathInput.value)
    })
    const scanBtn = button('Сканировать папку')
    scanBtn.addEventListener('click', () => void this.scan(this.pathInput.value))
    this.profileBtn = button('Разобрать профиль Chrome')
    this.profileBtn.hidden = true
    this.profileBtn.title = 'Прочитать профиль Chrome в этой папке и показать учётную запись, историю, загрузки, закладки, сайты с сохранёнными входами и автозаполнение. Пароли и карты не показываются.'
    this.profileBtn.addEventListener('click', () => void this.decodeProfile())

    this.previewBtn = button('Предпросмотр')
    this.previewBtn.title = 'Показать файл здесь: текст, Word, Excel, картинку или PDF. Также — двойной щелчок по файлу.'
    this.previewBtn.addEventListener('click', () => void this.preview())
    this.openBtn = button('Открыть копию')
    this.openBtn.title = 'Скопировать файл к себе и открыть. Изменения в копии на компьютер пользователя не попадут.'
    this.openBtn.addEventListener('click', () => void this.openCopy())
    this.clipBtn = button('Копировать в буфер')
    this.clipBtn.title = 'Скопировать файл к себе и положить в буфер обмена: дальше Ctrl+V в папку, письмо или чат.'
    this.clipBtn.addEventListener('click', () => void this.copyToClipboard())
    this.editBtn = button('Редактировать оригинал')
    this.editBtn.title = 'Изменить сам файл на компьютере пользователя. Перед правкой сохраняется резервная копия.'
    this.editBtn.addEventListener('click', () => void this.editOriginal())
    this.deleteBtn = button('Удалить файл', 'danger')
    this.deleteBtn.addEventListener('click', () => void this.deleteFile())
    this.fileButtons = [this.previewBtn, this.openBtn, this.clipBtn, this.editBtn, this.deleteBtn]
    this.updateButtons()

    panel.append(
      el('div', { class: 'field' }, [el('label', { text: 'Папка' }), this.pathInput]),
      actions(scanBtn, this.profileBtn),
      actions(...this.fileButtons),
    )
    this.listEl = el('div', { class: 'result-list' })
    panel.append(this.listEl)
    this.editsHost = el('div', { class: 'file-edits' })
    this.previewHost = el('div', {})
    this.editorHost = el('div', {})
    this.profileHost = el('div', {})
    this.root.append(panel, this.editsHost, this.previewHost, this.editorHost, this.profileHost)
  }

  private updateButtons(): void {
    const file = this.selected
    for (const b of this.fileButtons) b.disabled = !file
    if (!file) return
    const openable = canOpen(file.Name)
    this.openBtn.disabled = !openable
    this.editBtn.disabled = !openable
    this.openBtn.title = openable
      ? 'Скопировать файл к себе и открыть. Изменения в копии на компьютер пользователя не попадут.'
      : 'Программы и ярлыки не открываются. Скопируйте файл в буфер, если он нужен.'
  }

  private async scan(path: string): Promise<void> {
    const folder = path.trim()
    if (!folder) {
      toast('Укажите путь к папке.')
      return
    }
    const ip = this.creds.requireIP()
    if (!ip) return
    clear(this.previewHost)
    clear(this.editorHost)
    try {
      const result = await Go.ScanFolder(ip, this.creds.login, this.creds.password, folder)
      this.files = result.Files ?? []
      this.ip = ip
      this.folder = folder
    } catch (err) {
      toast(String(err))
      return
    }
    this.selected = null
    this.updateButtons()
    this.profileBtn.hidden = !isChromeProfile(this.files.map((f) => f.Name))
    clear(this.profileHost)
    clear(this.listEl)
    if (this.files.length === 0) {
      this.listEl.append(el('p', { class: 'hint', text: 'Файлы не найдены.' }))
      return
    }
    for (const file of this.files) {
      const radio = el('input', { type: 'radio', name: 'file' }) as HTMLInputElement
      const row = el('label', { class: 'result-row' }, [
        radio,
        el('div', { class: 'result-main' }, [
          el('div', { class: 'result-name', text: file.Name }),
          el('div', { class: 'result-meta', text: fileMeta(file) }),
        ]),
      ])
      radio.addEventListener('change', () => {
        this.selected = file
        this.updateButtons()
        for (const r of this.listEl.querySelectorAll('.result-row')) r.classList.remove('selected')
        row.classList.add('selected')
      })
      row.addEventListener('dblclick', () => {
        radio.checked = true
        radio.dispatchEvent(new Event('change'))
        void this.preview()
      })
      this.listEl.append(row)
    }
  }

  /** Выбранный файл и компьютер, на котором он лежит. */
  private target(): { ip: string; file: RemoteFile } | null {
    if (!this.selected || !this.ip) return null
    if (!this.creds.login || !this.creds.password) {
      toast('Введите логин и пароль.')
      return null
    }
    return { ip: this.ip, file: this.selected }
  }

  // --- Профиль Chrome -------------------------------------------------------

  private async decodeProfile(): Promise<void> {
    if (!this.ip || !this.folder) return
    if (!this.creds.login || !this.creds.password) {
      toast('Введите логин и пароль.')
      return
    }
    clear(this.profileHost)
    const panel = card('Профиль Chrome', 'Читаем профиль… Это может занять время: база истории бывает большой.')
    this.profileHost.append(panel)
    let report: ChromeReport
    try {
      report = await Go.DecodeChromeProfile(this.ip, this.creds.login, this.creds.password, this.folder)
    } catch (err) {
      clear(this.profileHost)
      toast(String(err))
      return
    }
    this.showProfile(report)
  }

  private showProfile(report: ChromeReport): void {
    clear(this.profileHost)
    const panel = card('Профиль Chrome',
      'Учётная запись, история, загрузки, закладки, сайты с сохранёнными входами и автозаполнение. Пароли, cookie и номера карт зашифрованы ключом Windows и не показываются.')
    panel.classList.add('chrome-card')
    panel.append(chromeReportView(report))
    const copyBtn = button('Копировать отчёт')
    copyBtn.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(chromeReportText(report))
        toast('Отчёт скопирован.')
      } catch {
        toast('Не удалось скопировать отчёт.')
      }
    })
    const closeBtn = button('Закрыть')
    closeBtn.addEventListener('click', () => clear(this.profileHost))
    panel.append(actions(copyBtn, closeBtn))
    this.profileHost.append(panel)
  }

  // --- Предпросмотр ---------------------------------------------------------

  private async preview(): Promise<void> {
    const t = this.target()
    if (!t) return
    clear(this.editorHost)
    this.showPreview(t.file, null)
    let result: PreviewResult
    try {
      result = await Go.PreviewRemoteFile(t.ip, this.creds.login, this.creds.password, t.file)
    } catch (err) {
      // Нет SMB (порт 445 закрыт) — небольшой текст ещё можно прочитать через WMI.
      if (t.file.IsText && t.file.Size <= MAX_INLINE_TEXT) {
        try {
          const doc = await Go.ReadRemoteFile(t.ip, this.creds.login, this.creds.password, t.file)
          this.showPreview(t.file, { kind: 'text', name: t.file.Name, ext: extOf(t.file.Name), size: t.file.Size, text: doc.Content, encoding: doc.Encoding } as PreviewResult)
          return
        } catch {
          // ниже покажем исходную ошибку
        }
      }
      clear(this.previewHost)
      toast(String(err))
      return
    }
    if (this.selected === t.file) this.showPreview(t.file, result)
  }

  /** result = null — файл ещё загружается. */
  private showPreview(file: RemoteFile, result: PreviewResult | null): void {
    clear(this.previewHost)
    const panel = card(`Предпросмотр: ${file.Name}`)
    panel.classList.add('file-preview')
    const meta = [fileMeta(file)]
    if (result?.encoding) meta.push(result.encoding)
    if (result?.truncated) meta.push('показано начало файла')
    panel.append(el('p', { class: 'hint', text: meta.join(' · ') }))
    panel.append(result ? previewView(result) : el('div', { class: 'qs-view qs-loading' }))
    const closeBtn = button('Закрыть')
    closeBtn.addEventListener('click', () => clear(this.previewHost))
    panel.append(actions(closeBtn))
    this.previewHost.append(panel)
  }

  // --- Копия себе -----------------------------------------------------------

  private async openCopy(): Promise<void> {
    const t = this.target()
    if (!t) return
    try {
      await Go.OpenRemoteFileCopy(t.ip, this.creds.login, this.creds.password, t.file)
      toast('Открыта копия. Изменения в ней на компьютер пользователя не попадут.')
    } catch (err) {
      toast(String(err))
    }
  }

  private async copyToClipboard(): Promise<void> {
    const t = this.target()
    if (!t) return
    try {
      await Go.CopyRemoteFileToClipboard(t.ip, this.creds.login, this.creds.password, t.file)
      toast(`«${t.file.Name}» в буфере обмена — вставьте его (Ctrl+V).`)
    } catch (err) {
      toast(String(err))
    }
  }

  // --- Правка оригинала -----------------------------------------------------

  private async editOriginal(): Promise<void> {
    const t = this.target()
    if (!t) return
    if (t.file.IsText && t.file.Size <= MAX_INLINE_TEXT) {
      await this.openInlineEditor(t.ip, t.file)
      return
    }
    const ok = await confirmAction('Правка оригинала',
      `Открыть «${t.file.Name}» на ${t.ip} для правки? Изменения сохранятся прямо на компьютер пользователя. ` +
      'Резервная копия файла до правки сохранится у вас.', false)
    if (!ok) return
    let edit: RemoteEdit
    try {
      edit = await Go.EditRemoteOriginal(t.ip, this.creds.login, this.creds.password, t.file)
    } catch (err) {
      toast(String(err))
      return
    }
    this.showEdit(edit)
  }

  /** Карточка открытого на правку оригинала: держит подключение, пока
   *  администратор не нажмёт «Завершить правку». */
  private showEdit(edit: RemoteEdit): void {
    const panel = card(`Правка оригинала: ${edit.name}`,
      `Файл открыт прямо с ${edit.ip} (${edit.path}). Сохраняйте в программе как обычно (Ctrl+S), ` +
      'затем закройте её и нажмите «Завершить правку».')
    panel.append(el('p', { class: 'hint', text: `Резервная копия до правки: ${edit.backupPath}` }))
    const againBtn = button('Открыть снова')
    againBtn.addEventListener('click', async () => {
      try {
        await Go.ReopenRemoteEdit(edit.id)
      } catch (err) {
        toast(String(err))
      }
    })
    const finishBtn = button('Завершить правку', 'primary')
    finishBtn.addEventListener('click', async () => {
      try {
        await Go.FinishRemoteEdit(edit.id)
        panel.remove()
        toast('Правка завершена.')
      } catch (err) {
        toast(String(err))
      }
    })
    panel.append(actions(againBtn, finishBtn))
    this.editsHost.append(panel)
  }

  private async openInlineEditor(ip: string, file: RemoteFile): Promise<void> {
    let doc: RemoteTextDocument
    try {
      doc = await Go.ReadRemoteFile(ip, this.creds.login, this.creds.password, file)
    } catch (err) {
      toast(String(err))
      return
    }
    clear(this.previewHost)
    clear(this.editorHost)
    const editor = card(`Правка оригинала: ${doc.File.Name}`, `Файл на ${ip}. При сохранении создаётся резервная копия рядом с оригиналом.`)
    const area = el('textarea', { class: 'inp', spellcheck: false }) as HTMLTextAreaElement
    area.value = doc.Content
    area.style.minHeight = '260px'
    const saveBtn = button('Сохранить изменения', 'primary')
    saveBtn.addEventListener('click', async () => {
      const ok = await confirmAction('Сохранение файла', `Перезаписать «${doc.File.Name}» на ${ip}? Будет создана резервная копия.`, false)
      if (!ok) return
      try {
        await Go.SaveRemoteFile(ip, this.creds.login, this.creds.password, doc, area.value)
        toast('Файл сохранён. Подробности в журнале.')
        clear(this.editorHost)
      } catch (err) {
        toast(String(err))
      }
    })
    const closeBtn = button('Закрыть без сохранения')
    closeBtn.addEventListener('click', () => clear(this.editorHost))
    editor.append(el('div', { class: 'field' }, [area]), actions(saveBtn, closeBtn))
    this.editorHost.append(editor)
  }

  // --- Удаление -------------------------------------------------------------

  private async deleteFile(): Promise<void> {
    const t = this.target()
    if (!t) return
    const ok = await confirmAction('Удаление файла', `Удалить «${t.file.Name}» на ${t.ip}? Действие необратимо.`)
    if (!ok) return
    try {
      await Go.DeleteRemoteFile(t.ip, this.creds.login, this.creds.password, t.file)
      toast('Файл удалён. Подробности в журнале.')
      this.files = this.files.filter((f) => f !== t.file)
      this.listEl.querySelectorAll('.result-row.selected').forEach((row) => row.remove())
      this.selected = null
      this.updateButtons()
      clear(this.previewHost)
    } catch (err) {
      toast(String(err))
    }
  }
}
