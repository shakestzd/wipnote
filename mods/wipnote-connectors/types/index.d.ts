/** Which connectors this session held back, by the name /mcp lists. */
export type Connectors = {
  held: string[]
  /** Turned on in this session: a later join, such as a reconnect, passes */
  on: string[]
}

declare module 'claude-code' {
  interface PluginState {
    'wipnote-connectors': { connectors: Shaped<Connectors> }
  }
}
