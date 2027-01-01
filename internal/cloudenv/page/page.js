const byId = id => document.getElementById(id)
const said = byId('said')
const reader = byId('reader')
const settings = JSON.parse(byId('all').textContent)
const fields = { script: settings.script, vars: settings.variables }
const value = key => fields[key] ?? byId(key).textContent

function selectCloud() {
  const selected = document.querySelector('input[name=cloud]:checked').value
  document.querySelectorAll('[data-cloud]').forEach(el => {
    el.hidden = el.dataset.cloud !== selected
  })
  said.textContent = ''
}
document.querySelector('[role=radiogroup]').addEventListener('change', selectCloud)
selectCloud()

function show(button) {
  const key = button.dataset.read || button.dataset.copy
  const text = value(key)
  const language = { script: 'bash', vars: 'ini' }[key]
  const out = reader.querySelector('pre')
  byId('rt').textContent = button.title.replace(/^(Read|Copy) /, '').replace(/^./, c => c.toUpperCase()) || 'Settings'
  out.classList.toggle('code', !!language)
  if (language && window.hljs?.getLanguage(language)) {
    out.innerHTML = hljs.highlight(text, {language}).value
  } else {
    out.textContent = text
  }
  reader.showModal()
  reader.focus()
  out.scrollTo(0, 0)
}

function confirmCopy(button) {
  if (button.classList.contains('ok')) return
  const svg = button.querySelector('svg')
  const name = button.getAttribute('aria-label')
  const tick = byId('tick').content.firstElementChild.cloneNode(true)
  svg.replaceWith(tick)
  button.classList.add('ok')
  button.setAttribute('aria-label', 'Copied')
  setTimeout(() => {
    tick.replaceWith(svg)
    button.classList.remove('ok')
    if (name) button.setAttribute('aria-label', name)
    else button.removeAttribute('aria-label')
  }, 1500)
}

document.addEventListener('click', async event => {
  const button = event.target.closest('button')
  if (!button) return
  if (button.dataset.read) return show(button)
  if (!button.dataset.copy) return
  try {
    await navigator.clipboard.writeText(value(button.dataset.copy))
  } catch {
    said.textContent = 'Chrome refused the clipboard. Select the text and copy it.'
    return show(button)
  }
  said.textContent = ''
  confirmCopy(button)
})
byId('mark').addEventListener('click', event => {
  event.preventDefault()
  said.textContent = 'Drag this button to the bookmarks bar.'
})
