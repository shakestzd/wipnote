import type { Change, Toggle } from '../../types'
import { short } from '../model'
import type { Screen } from './shared'

function changeFor(t: Toggle): Change {
  if (t.kind === 'plugin') return { verb: 'set', key: `enabledPlugins.${t.name}`, value: String(!t.isOn) }
  return t.isOn ? { verb: 'set', key: `skillOverrides.${t.name}`, value: '"off"' } : { verb: 'unset', key: `skillOverrides.${t.name}` }
}

function row(s: Screen, t: Toggle) {
  const { Box, Button, Text } = s.ui
  // The CLI splits a key on dots, so a dotted name cannot be addressed.
  const dotted = t.name.includes('.')
  return (
    <Box key={`${t.kind}:${t.name}`} gap={1}>
      <Text dimColor={!t.isOn}>{`${t.isOn ? '●' : '○'} ${t.name}`}</Text>
      {dotted ? (
        <Text dimColor>{`edit in ${short(t.file, s.model.home)} (dotted name)`}</Text>
      ) : (
        <Button key={`${t.kind}:${t.name}`} label={t.isOn ? 'Turn off' : 'Turn on'} onPress={() => s.act.preview(t.file, changeFor(t))} />
      )}
    </Box>
  )
}

export function PluginsView(s: Screen) {
  const { Box, Text } = s.ui
  return (
    <Box flexDirection="column">
      {(['plugin', 'skill'] as const).map(kind => {
        const rows = s.model.toggles.filter(t => t.kind === kind)
        return (
          <Box key={kind} flexDirection="column">
            <Text bold>{kind === 'plugin' ? 'Plugins' : 'Skills'}</Text>
            {rows.length === 0 ? <Text dimColor>None.</Text> : rows.map(t => row(s, t))}
          </Box>
        )
      })}
    </Box>
  )
}
