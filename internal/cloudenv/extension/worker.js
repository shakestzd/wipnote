// Decides when fill.js runs: only on a click of the toolbar icon, and only on
// claude.ai. A service worker can stop at any time, so it keeps no state.
const ORIGIN = 'https://claude.ai'
const FORM_PAGE = ORIGIN + '/code'

const originOf = (address) => {
  try {
    return new URL(address).origin
  } catch {
    return undefined
  }
}

const report = async (tabId, error) => {
  await chrome.action.setBadgeText({ tabId, text: '!' })
  await chrome.action.setTitle({ tabId, title: chrome.runtime.getManifest().name + ': ' + error.message })
}

const fill = async (tabId) => {
  try {
    await chrome.scripting.executeScript({ target: { tabId }, files: ['fill.js'] })
  } catch (error) {
    await report(tabId, error)
    return
  }
  // A failure from an earlier click no longer holds.
  await chrome.action.setBadgeText({ tabId, text: '' })
  await chrome.action.setTitle({ tabId, title: chrome.runtime.getManifest().name })
}

chrome.action.onClicked.addListener(async (tab) => {
  if (originOf(tab.url) === ORIGIN) await fill(tab.id)
  else await chrome.tabs.create({ url: FORM_PAGE })
})
