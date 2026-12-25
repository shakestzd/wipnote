import type { EngineInterface, On } from 'claude-code'
import { expect, test } from 'claude-code/testing'

import { connectorsOf, findConnector, shortNames } from '../hooks/names'
import { register } from '../hooks/register'

const NOTION = 'claude.ai Notion'
const DRIVE = 'claude.ai Google Drive'

type Hook = ($: EngineInterface, e: unknown, next: unknown) => Promise<unknown>
type Joined = { value: { isConnected: boolean } }

/**
 * The mod's own hooks over a stand-in engine. The test kit's `$` cannot raise
 * mcp.connect, which only the engine does as a server joins the session.
 */
function session(env: Record<string, string> = { WIPNOTE_HOLD_CONNECTORS: '1' }, deniedMcpServers: unknown = undefined) {
  const hooks = new Map<string, Hook>()
  register(((event: string, ...rest: unknown[]) => void hooks.set(event, rest.at(-1) as Hook)) as unknown as On, {} as never)
  const state = new Map<string, { value: unknown; version: number }>()
  const w = { dialed: [] as string[], tools: [] as string[], live: [] as string[], refuse: false }
  const dial = async (server: string) => {
    if (w.refuse) return { isConnected: false, reason: 'auth', message: 'needs sign-in' }
    w.dialed.push(server)
    w.live.push(`mcp__${server.replace(/[. ]/g, '_')}__search`)
    return { isConnected: true, server }
  }
  const $ = {
    env: { get: async (name: string) => env[name] },
    mcp: { connect: dial },
    settings: { read: async () => deniedMcpServers },
    tool: {
      register: async (tool: { name: string }) => void w.tools.push(tool.name),
      list: async () => w.live.map(name => ({ name })),
    },
    command: { register: async () => undefined },
    state: {
      get: async (ref: { key: string }) => state.get(ref.key) ?? { value: undefined, version: 0 },
      set: async (ref: { key: string }, value: unknown) => {
        const version = (state.get(ref.key)?.version ?? 0) + 1
        state.set(ref.key, { value, version })
        return { isSet: true, version }
      },
    },
  } as unknown as EngineInterface
  const raise = (event: string, e: unknown, beneath: (e: never) => unknown, plugin = 'engine') =>
    hooks.get(event)?.(
      $,
      e,
      Object.assign(async (passed: never) => beneath(passed), { origin: { plugin, tier: 'core' } }),
    )
  return {
    w,
    start: () => raise('session.start', { cwd: '/' }, e => e),
    join: async (server: string, plugin?: string) => {
      const got = await raise('mcp.connect', { server }, async (e: { server: string }) => ({ value: await dial(e.server) }), plugin)
      return (got as Joined).value.isConnected
    },
    connect: async (name?: string) => JSON.stringify(await raise('tool.call', { name }, () => undefined)),
  }
}

test('a connector is held at the start and one call turns on only that one', async () => {
  const { w, start, join, connect } = session()
  await start()
  expect(w.tools).toEqual(['connect'])
  for (const server of [NOTION, DRIVE]) expect(await join(server)).toBe(false)
  expect(w.dialed).toEqual([])

  expect(await connect()).toContain('turned on: Google Drive, Notion.')
  expect(await connect('notion')).toContain('Notion is on')
  expect(w.dialed).toEqual([NOTION])
  expect(await connect()).toContain('turned on: Google Drive. On: Notion.')

  // A reconnect of the one that is on passes; the other is still held.
  expect(await join(NOTION)).toBe(true)
  expect(await join(DRIVE)).toBe(false)
})

test('a connector that cannot connect stays off and says why', async () => {
  const { w, start, join, connect } = session()
  await start()
  await join(NOTION)
  w.refuse = true
  expect(await connect('Notion')).toContain('did not turn on (auth): needs sign-in')
  expect(await connect()).toContain('turned on: Notion.')
})

test('a connector left on by /resume inside the session is still listed as on', async () => {
  // The saved lists are empty again, and only the held one was raised.
  const { w, start, join, connect } = session()
  await start()
  await join(DRIVE)
  w.live = ['Bash', 'mcp__claude_ai_Notion__fetch', 'mcp__claude_ai_Notion__search']
  expect(await connect()).toContain('turned on: Google Drive. On: Notion.')
  expect(await connect('notion')).toContain('already on')
  expect(await join(NOTION)).toBe(true)
})

test('a connector that went off after it was turned on is not called on', async () => {
  const { w, start, join, connect } = session()
  await start()
  await join(NOTION)
  await connect('Notion')
  w.live = []
  w.refuse = true
  expect(await connect()).toContain('not connected now: Notion.')
  expect(await connect('Notion')).toContain('did not turn on')
  w.refuse = false
  expect(await connect('Notion')).toContain('Notion is on')
})

test('a connector that a setting blocks says which setting', async () => {
  const { w, start, connect } = session(undefined, [{ serverName: 'claude.ai Gmail' }, { serverUrl: 'https://x.test/*' }])
  await start()
  expect(await connect('Gmail')).toContain('denyMcpServers')
  expect(await connect()).toContain('Blocked by a setting: Gmail.')
  expect(w.dialed).toEqual([])
})

test('other MCP servers, and a connector another mod asks for, join as before', async () => {
  const { w, start, join } = session()
  await start()
  await join('plugin:cloudflare:docs')
  await join(NOTION, 'some-mod')
  expect(w.dialed).toEqual(['plugin:cloudflare:docs', NOTION])
})

test('without WIPNOTE_HOLD_CONNECTORS nothing is held and no tool is added', async () => {
  const { w, start, join } = session({})
  await start()
  await join(NOTION)
  expect(w.dialed).toEqual([NOTION])
  expect(w.tools).toEqual([])
})

test('a connector is found by any spelling of its name', () => {
  for (const asked of ['Google Drive', ' google drive ', 'claude.ai Google Drive', 'claude_ai_Google_Drive', 'google-drive']) {
    expect(findConnector(asked, [NOTION, DRIVE])).toBe(DRIVE)
  }
  expect(findConnector('Slack', [NOTION, DRIVE])).toBeUndefined()
  expect(connectorsOf(['Read', 'mcp__claude_ai_Google_Drive__search_files', 'mcp__x__y'])).toEqual([DRIVE])
  expect(shortNames([NOTION, DRIVE])).toBe('Google Drive, Notion')
})
