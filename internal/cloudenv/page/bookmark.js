// This bookmark depends on the structure of the claude.ai form.
// Fills in the open "Add cloud environment" form at claude.ai. The person reviews it and saves it.
// It reads the clipboard once per click and the form. It sends nothing and never saves.
{
  const text = (el) => (el.textContent || '').trim()
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  const until = async (find) => { for (let i = 0; i < 30; i++) { const v = find(); if (v) return v; await sleep(100) } }
  const ROWS = ['Allowed domains', 'Network secrets', 'Setup script', 'Environment variables']
  const show = (lines, host = document.body) => {
    document.getElementById('wipnote-fill')?.remove()
    const box = document.createElement('div')
    box.id = 'wipnote-fill'
    box.setAttribute('role', 'status')
    box.style.cssText = 'position:fixed;left:16px;bottom:16px;z-index:2147483647;max-width:380px;padding:14px 16px;border-radius:8px;border:1px solid light-dark(#d4d4cc,#3a3a42);background:light-dark(#ffffff,#18181c);color:light-dark(#1a1a1e,#f0f0ed);font:14px/1.5 system-ui;box-shadow:0 12px 32px #0003;white-space:pre-line'
    box.textContent = lines.join('\n') + '\n\nClick this note to close it.'
    box.onclick = () => box.remove()
    host.append(box)
  }
  const form = [...document.querySelectorAll('[role=dialog]')].filter((d) => ROWS.slice(-2).every((r) => text(d).includes(r))).pop()
  const parse = (raw) => { try { const v = JSON.parse(raw); return v.wipnoteCloudEnvironment === 1 ? v : undefined } catch { return undefined } }
  const ask = () => new Promise((resolve) => {
    document.getElementById('wipnote-fill')?.remove()
    const box = document.createElement('div')
    box.id = 'wipnote-fill'
    box.style.cssText = 'position:sticky;bottom:0;z-index:2147483647;padding:14px 16px;border-radius:8px;border:1px solid light-dark(#d4d4cc,#3a3a42);background:light-dark(#ffffff,#18181c);color:light-dark(#1a1a1e,#f0f0ed);font:14px/1.5 system-ui;box-shadow:0 12px 32px #0003'
    const label = document.createElement('label')
    label.textContent = 'wipnote: press Copy settings on the wipnote page, then paste here. '
    const field = document.createElement('textarea')
    field.rows = 2
    field.style.cssText = 'display:block;width:100%;margin-top:8px;background:light-dark(#ffffff,#18181c);color:light-dark(#1a1a1e,#f0f0ed);border:1px solid light-dark(#d4d4cc,#3a3a42);border-radius:6px'
    field.addEventListener('input', (e) => { e.stopPropagation(); const v = parse(field.value); if (v) { box.remove(); resolve(v) } else label.firstChild.textContent = 'wipnote: that is not a copied wipnote environment. Try again. ' })
    label.append(field)
    box.append(label)
    form.append(box)
    field.focus()
  })
  const row = (name) => [...form.querySelectorAll('button,[role=button]')].find((b) => text(b).startsWith(name))
  const between = (name, selector) => {
    const start = row(name), next = row(ROWS[ROWS.indexOf(name) + 1])
    return [...form.querySelectorAll(selector)].find((el) => start && start.compareDocumentPosition(el) & 4 && !start.contains(el) && (!next || next.compareDocumentPosition(el) & 2))
  }
  const open = async (name, selector) => {
    if (!between(name, selector)) row(name)?.click()
    return until(() => between(name, selector))
  }
  const type = (el, value) => {
    const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement : HTMLInputElement
    Object.getOwnPropertyDescriptor(proto.prototype, 'value').set.call(el, value)
    el.dispatchEvent(new Event('input', { bubbles: true }))
    return el.value === value
  }
  const plain = async (el, value) => {
    if (!el) return 'not found'
    if (el.value.trim() === value.trim()) return 'done'
    if (el.value.trim()) return 'has other text'
    return type(el, value) ? 'done' : 'not accepted'
  }
  const EDITOR = '[contenteditable]:not([contenteditable=false]),[role=textbox],textarea'
  const PANEL = EDITOR + ',input[type=file]'
  // What the panel holds, as tag and class names only, so that a changed form can be reported.
  const describe = () => {
    const seen = new Set()
    const start = row('Setup script'), next = row('Environment variables')
    for (const el of form.querySelectorAll('*')) {
      if (!start || !(start.compareDocumentPosition(el) & 4) || start.contains(el)) continue
      if (next && (next === el || !(next.compareDocumentPosition(el) & 2))) break
      const cls = typeof el.className === 'string' ? el.className.split(/\s+/).filter((c) => /editor|cm-|monaco|code|ace/i.test(c)).slice(0, 2).join('.') : ''
      if (cls || /-|IFRAME|PRE|INPUT|TEXTAREA/.test(el.tagName)) seen.add(el.tagName.toLowerCase() + (el.type ? ':' + el.type : '') + (cls ? '.' + cls : '') + (el.shadowRoot ? '#shadow' : ''))
    }
    return [...seen].slice(0, 12).join(', ') || 'nothing known'
  }
  const script = async (value) => {
    const emptyRow = () => /not set\s*$/i.test(row('Setup script')?.textContent || '')
    const filled = () => row('Setup script') && !emptyRow()
    const skipped = 'cannot confirm the script is empty. Check it and use Choose file if needed'
    const empty = () => {
      if (!emptyRow()) return false
      const file = between('Setup script', 'input[type=file]')
      if (file && file.files?.length !== 0) return false
      const editor = between('Setup script', EDITOR)
      if (!editor) return true
      if (editor.closest('.monaco-editor,.ace_editor')) return false
      if (editor.tagName === 'TEXTAREA') return editor.value === ''
      // The grey example of an empty editor is an element inside it, not text that someone wrote.
      const typed = editor.cloneNode(true)
      typed.querySelectorAll('.cm-placeholder').forEach((example) => example.remove())
      return editor.isContentEditable && typed.textContent === ''
    }
    if (!emptyRow()) return skipped
    if (!(await open('Setup script', PANEL))) return 'not found (' + describe() + ')'
    await sleep(300)
    const file = between('Setup script', 'input[type=file]')
    const data = new DataTransfer()
    if (file) {
      data.items.add(new File([value], 'setup.sh', { type: 'text/plain' }))
      if (!empty() || file !== between('Setup script', 'input[type=file]')) return skipped
      file.files = data.files
      file.dispatchEvent(new Event('input', { bubbles: true }))
      file.dispatchEvent(new Event('change', { bubbles: true }))
      if (await until(filled)) return 'done'
    }
    const el = between('Setup script', EDITOR)
    if (!el) return 'not accepted (' + describe() + ')'
    if (!empty()) return skipped
    if (el.tagName === 'TEXTAREA') return plain(el, value)
    const clip = new DataTransfer()
    clip.setData('text/plain', value)
    el.focus()
    if (!empty() || el !== between('Setup script', EDITOR)) return skipped
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: clip, bubbles: true, cancelable: true }))
    return (await until(filled)) ? 'done' : 'not accepted (' + describe() + ')'
  }

  void (async () => {
    if (!form) return show(['wipnote: the form is not open.', 'Open Settings > Code > Cloud environments > Add, then click the bookmark again.'])

    const read = navigator.clipboard?.readText ? navigator.clipboard.readText().catch(() => '') : Promise.resolve('')
    const env = parse(await Promise.race([read, sleep(8000).then(() => '')])) || (await ask())

    const name = [...form.querySelectorAll('input')].find((i) => i.type === 'text' && row('Setup script')?.compareDocumentPosition(i) & 2)
    const result = {
      Name: await plain(name, env.name),
      'Setup script': await script(env.script),
      'Environment variables': await plain(await open('Environment variables', 'textarea'), env.variables),
    }
    if (env.hosts) result['Allowed domains'] = await plain(await open('Allowed domains', 'textarea'), env.hosts)
    const want = { none: 'None', limited: 'Limited', full: 'Full' }[env.network]
    const network = [...form.querySelectorAll('button,[role=combobox]')].some((b) => text(b) === want)
    result['Network access'] = network ? 'done' : 'choose ' + want
    const bad = Object.entries(result).filter(([, v]) => v !== 'done')
    show([
      bad.length ? 'wipnote: some fields need you.' : 'wipnote: the form is filled in.',
      ...Object.entries(result).map(([k, v]) => (v === 'done' ? '✓ ' : '✗ ') + k + (v === 'done' ? '' : ': ' + v)),
      '',
      'You do the rest: add the repository ' + (env.repository || 'for this project') + ', read the script, then save.',
    ], form)
  })()
}
