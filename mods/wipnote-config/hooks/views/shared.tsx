import type { EngineInterface } from 'claude-code'

import type { Change, Loaded, Pending, Tab, View } from '../../types'

export type UI = ReturnType<EngineInterface['ui']['resolve']>

/** What a press can do; the render hook builds it, since `$` cannot be kept in an object. */
export type Actions = {
  open: (tab: Tab) => unknown
  reload: () => unknown
  select: (file: string) => unknown
  edit: (file: string) => unknown
  type: (line: string) => unknown
  preview: (file: string, change: Change) => unknown
  why: (tool: string) => unknown
  version: (id: string) => unknown
  rollback: (version: string, file: string) => unknown
  confirm: () => unknown
  dismiss: () => unknown
}

/** What a view draws from and what its presses call. */
export type Screen = { ui: UI; model: Loaded; view: View; act: Actions; isPending: boolean }

/** A Code element's source, cut so a long file cannot flood the pane. */
export function clip(text: string): string {
  return text.length > 20_000 ? `${text.slice(0, 20_000)}\n… cut` : text
}

export function PendingBox(ui: UI, p: Pending, on: Actions) {
  const { Box, Button, Code, Text } = ui
  return (
    <Box flexDirection="column">
      <Text bold>{p.title}</Text>
      {p.diff !== '' ? <Code source={clip(p.diff)} format="diff" /> : null}
      {p.message !== '' ? <Text color={p.canConfirm ? 'warning' : 'error'}>{p.message}</Text> : null}
      {p.backup !== '' ? <Text color="success">{`Saved. Backup: ${p.backup}`}</Text> : null}
      <Box gap={1}>
        {p.canConfirm ? <Button key="confirm" label="Confirm" onPress={async () => void (await on.confirm())} /> : null}
        <Button key="cancel" label={p.canConfirm ? 'Cancel' : 'Dismiss'} onPress={async () => void (await on.dismiss())} />
      </Box>
    </Box>
  )
}
