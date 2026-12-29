// The pane's tree: fallback states, the tabs, the pending change and one view.
import type { Model, Pending, Tab, View } from '../types'
import { FilesView } from './views/files'
import { FindingsView } from './views/findings'
import { HistoryView } from './views/history'
import { PermissionsView } from './views/permissions'
import { PluginsView } from './views/plugins'
import { type Actions, PendingBox, type Screen, type UI } from './views/shared'

const VIEWS: Record<Tab, (s: Screen) => ReturnType<typeof FilesView>> = {
  files: FilesView,
  permissions: PermissionsView,
  plugins: PluginsView,
  history: HistoryView,
  findings: FindingsView,
}

const TABS: [Tab, string][] = [
  ['files', 'Files'],
  ['permissions', 'Permissions'],
  ['plugins', 'Plugins and skills'],
  ['history', 'History'],
  ['findings', 'Findings'],
]

function fallback({ Box, Text }: UI, model: Exclude<Model, { status: 'ready' }> | null) {
  if (model === null) return <Text dimColor>Reading your configuration…</Text>
  return (
    <Box flexDirection="column">
      <Text bold>{model.status === 'unsupported' ? 'This wipnote has no config command' : 'Configuration could not be read'}</Text>
      <Text dimColor>{model.status === 'unsupported' ? 'Update wipnote, then run /config-pane again.' : model.reason}</Text>
    </Box>
  )
}

export function paneTree(ui: UI, act: Actions, model: Model | null, view: View, pending: Pending | null) {
  if (model?.status !== 'ready') return fallback(ui, model)
  const { Box, Button, Text } = ui
  return (
    <Box flexDirection="column">
      <Box gap={1} flexWrap="wrap">
        {TABS.map(([id, label]) => (
          <Button key={`tab-${id}`} label={id === view.tab ? `› ${label}` : label} onPress={() => act.open(id)} />
        ))}
        <Button key="reload" label="Reload" onPress={() => act.reload()} />
      </Box>
      {pending !== null ? PendingBox(ui, pending, act) : null}
      {view.notice !== '' ? <Text color="warning">{view.notice}</Text> : null}
      {VIEWS[view.tab]({ ui, model, view, act, isPending: pending !== null })}
    </Box>
  )
}
