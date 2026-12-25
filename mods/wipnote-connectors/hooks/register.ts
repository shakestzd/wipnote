import type { EngineInterface, Register } from 'claude-code'
import { atom, read, update } from 'claude-code'

import type { Connectors } from '../types'
import { connectorsOf, deniedConnectors, findConnector, isConnector, shortNames } from './names'

const NONE: Connectors = { held: [], on: [] }

// State, not a module variable: it outlives a reload of the mod, and Claude
// Code does not raise mcp.connect again for a server that is still held.
const connectors = atom({ plugin: 'wipnote-connectors', key: 'connectors' } as const, NONE, { shape: 'connectors-1' })

const add = (list: string[], name: string) => (list.includes(name) ? list : [...list, name])

/**
 * The saved lists, plus the connectors whose tools the session has right now.
 * /resume inside a session starts the saved lists again, and Claude Code then
 * raises mcp.connect only for the servers that are still held. One that was
 * turned on can also go off again, by /mcp disable or a lost connection.
 */
async function current($: EngineInterface): Promise<Connectors & { live: string[] }> {
  const live = connectorsOf((await $.tool.list()).map(tool => tool.name))
  const saved = await update($, connectors, old => ({
    held: old.held.filter(name => findConnector(name, live) === undefined),
    on: [...old.on, ...live.filter(name => findConnector(name, old.on) === undefined)],
  }))
  return { ...saved, live }
}

/** What is on, off and blocked, in short sentences. */
function listing({ held, on, live }: Connectors & { live: string[] }, denied: string[]): string {
  const parts = [`Off, and can be turned on: ${shortNames(held) || 'none'}.`]
  if (live.length > 0) parts.push(`On: ${shortNames(live)}.`)
  const lost = on.filter(name => findConnector(name, live) === undefined)
  if (lost.length > 0) parts.push(`Turned on earlier, but not connected now: ${shortNames(lost)}.`)
  if (denied.length > 0) parts.push(`Blocked by a setting: ${shortNames(denied)}.`)
  return parts.join(' ')
}

/** Turns on the connector `asked` names; the answer is for Claude and the person alike. */
async function connect($: EngineInterface, asked: string): Promise<string> {
  const now = await current($)
  const denied = deniedConnectors(await $.settings.read({ key: 'deniedMcpServers' }).catch(() => undefined))
  if (asked.trim() === '') return listing(now, denied)
  if (findConnector(asked, now.live) !== undefined) return `${asked} is already on.`
  const blocked = findConnector(asked, denied)
  if (blocked !== undefined) {
    return `${blocked} is blocked and cannot be turned on in this session. To allow it in new sessions, the user takes it out of launch.claude.startup.denyMcpServers in ~/.wipnote/config.json, or out of deniedMcpServers in Claude Code's settings.`
  }
  const server = findConnector(asked, [...now.held, ...now.on])
  if (server === undefined) return `This session has no connector named "${asked}". ${listing(now, denied)}`
  const got = await $.mcp.connect(server)
  if (!got.isConnected) return `${server} did not turn on (${got.reason}): ${got.message}`
  await update($, connectors, old => ({ held: old.held.filter(name => name !== server), on: add(old.on, server) }))
  return `${server} is on for the rest of this session. Its tools are available now; find them with ToolSearch if they are not listed.`
}

export const register: Register = on => {
  // Answering without next holds the server: nothing is dialed, so neither its
  // tools nor its instructions reach the context.
  on('mcp.connect', async ($, e, next) => {
    if (next.origin.plugin !== 'engine' || !isConnector(e.server)) return next(e)
    if ((await $.env.get('WIPNOTE_HOLD_CONNECTORS')) !== '1') return next(e)
    if (findConnector(e.server, (await read($, connectors)).on) !== undefined) return next(e)
    await update($, connectors, old => ({ ...old, held: add(old.held, e.server) }))
    return { value: { isConnected: false, reason: 'disabled', message: `Off until asked for: /connectors ${shortNames([e.server])}` } }
  })

  on('session.start', async ($, e, next) => {
    if ((await $.env.get('WIPNOTE_HOLD_CONNECTORS')) === '1') {
      // The description names no connector: the held list can still grow after
      // the first request, and a changed description would rebuild the cache.
      await $.tool.register({
        name: 'connect',
        description:
          "Turn on one of the user's claude.ai connectors (such as Notion, Atlassian, Gmail or Google Drive). All of them start off to keep the context small, so their tools are missing until you call this. When a task needs one of these services, call this first, before you try a browser or say that you have no access. Its tools work in the same turn and stay for this session. Leave out `name` to list the connectors.",
        inputSchema: { type: 'object', properties: { name: { type: 'string', description: 'The connector, such as "Notion"' } } },
        isDeferred: false,
      })
      await $.command.register({ name: 'connectors', description: 'List the connectors, or turn one on: /connectors Notion', argumentHint: '[name]' })
    }
    return next(e)
  })

  on('tool.call', { tool: 'mcp__wipnote-connectors__connect' }, async ($, e) => {
    const { name } = e as { name?: unknown }
    return { result: await connect($, typeof name === 'string' ? name : '') }
  })

  on('command.run', { command: 'connectors' }, async ($, e) => ({ text: await connect($, e.args) }))
}
