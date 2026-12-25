const PREFIX = 'claude.ai '

/** A connector of the person's claude.ai account, not a plugin's or a project's MCP server. */
export const isConnector = (server: string) => server.startsWith(PREFIX)

/** "claude.ai Google Drive", "claude_ai_Google_Drive" and "google drive" are one name. */
const plain = (name: string) =>
  name
    .trim()
    .toLowerCase()
    .replace(/[\s._-]+/g, ' ')
    .replace(/^claude ai /, '')

export const findConnector = (asked: string, known: readonly string[]) => known.find(name => plain(name) === plain(asked))

/** The names without their common prefix, sorted: what a person calls them. */
export const shortNames = (servers: readonly string[]) =>
  servers
    .map(name => name.slice(PREFIX.length))
    .sort()
    .join(', ')

/** The connectors whose tools the session has: mcp__claude_ai_Google_Drive__search is Google Drive's. */
export function connectorsOf(tools: readonly string[]): string[] {
  const names = tools.flatMap(tool => /^mcp__claude_ai_(.+?)__/.exec(tool)?.[1] ?? [])
  return [...new Set(names)].map(name => PREFIX + name.replaceAll('_', ' '))
}

/** The connectors that a deniedMcpServers setting blocks by name. */
export function deniedConnectors(setting: unknown): string[] {
  if (!Array.isArray(setting)) return []
  return setting.map(entry => (entry as { serverName?: unknown } | null)?.serverName).filter(name => typeof name === 'string' && isConnector(name)) as string[]
}
