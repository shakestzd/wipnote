// Runs worker.js with a stand-in for the chrome object.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const source = readFileSync(new URL('../worker.js', import.meta.url), 'utf8')

// Loads the worker and clicks its icon once on a tab with this address.
const click = async (url, failure) => {
  const calls = { injected: [], opened: [], badge: [], title: [] }
  let listener
  const chrome = {
    action: {
      onClicked: { addListener: (fn) => { listener = fn } },
      setBadgeText: async (v) => calls.badge.push(v),
      setTitle: async (v) => calls.title.push(v),
    },
    runtime: { getManifest: () => ({ name: 'wipnote cloud setup' }) },
    scripting: {
      executeScript: async (v) => {
        if (failure) throw new Error(failure)
        calls.injected.push(v)
      },
    },
    tabs: { create: async (v) => calls.opened.push(v) },
  }
  vm.runInNewContext(source, { chrome, URL })
  await listener(url === undefined ? { id: 7 } : { id: 7, url })
  // Values made inside the vm have other prototypes.
  return JSON.parse(JSON.stringify(calls))
}

for (const url of ['https://claude.ai/code', 'https://claude.ai/settings?x=1#y']) {
  test('injects on ' + url, async () => {
    const calls = await click(url)
    assert.deepEqual(calls.injected, [{ target: { tabId: 7 }, files: ['fill.js'] }])
    assert.deepEqual(calls.opened, [])
    assert.deepEqual(calls.badge, [{ tabId: 7, text: '' }])
  })
}

const others = [
  'https://claude.ai.example.com/code',
  'https://example.com/?u=https://claude.ai',
  'https://claude.ai@example.com/',
  'http://claude.ai/code',
  'chrome://newtab/',
  '',
  undefined,
]
for (const url of others) {
  test('opens claude.ai instead of injecting on ' + JSON.stringify(url), async () => {
    const calls = await click(url)
    assert.deepEqual(calls.injected, [])
    assert.deepEqual(calls.opened, [{ url: 'https://claude.ai/code' }])
  })
}

test('a failed injection shows a badge and its reason for that tab', async () => {
  const calls = await click('https://claude.ai/code', 'Cannot access contents of the page')
  assert.deepEqual(calls.badge, [{ tabId: 7, text: '!' }])
  assert.deepEqual(calls.title, [{ tabId: 7, title: 'wipnote cloud setup: Cannot access contents of the page' }])
  assert.deepEqual(calls.opened, [])
})
