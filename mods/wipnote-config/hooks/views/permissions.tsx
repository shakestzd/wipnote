import type { Explanation, Loaded, Rule } from '../../types'
import { short } from '../model'
import type { Screen } from './shared'

function ruleRow(s: Screen, file: string, r: Rule) {
  const { Box, Button, Text } = s.ui
  const change = { verb: 'remove' as const, key: 'permissions.deny', value: JSON.stringify(r.rule) }
  return (
    <Box key={`${r.list}:${r.index}`} gap={1}>
      <Text color={r.list === 'deny' ? 'error' : r.list === 'ask' ? 'warning' : 'success'}>{`${r.list.padEnd(5)} ${r.rule}`}</Text>
      {r.list === 'deny' ? <Button key={`deny:${file}:${r.index}`} label="Remove" onPress={() => s.act.preview(file, change)} /> : null}
    </Box>
  )
}

function byFile(s: Screen, group: Loaded['rules'][number]) {
  const { Box, Text } = s.ui
  return (
    <Box key={group.file} flexDirection="column">
      <Text bold>{`${short(group.file, s.model.home)} · ${group.writer}`}</Text>
      {group.rules.map(r => ruleRow(s, group.file, r))}
    </Box>
  )
}

function explanation(s: Screen, e: Explanation) {
  const { Box, Text } = s.ui
  const uses = e.commands?.length ? `needed by ${e.commands.join(', ')}` : e.mentioned_by?.length ? `mentioned by ${e.mentioned_by.join(', ')} (a guess)` : ''
  return (
    <Box key={e.tool} flexDirection="column">
      <Text bold>{`${e.tool} is ${e.denied ? 'denied' : 'not denied'}`}</Text>
      {[...e.matches, ...(e.limited_by ?? [])].map((m, i) => (
        <Text key={`m${i}`} dimColor>{`  ${m.list} ${m.rule} in ${short(m.path, s.model.home)} (${m.writer})`}</Text>
      ))}
      {uses !== '' ? <Text dimColor>{`  ${uses}`}</Text> : null}
      {e.restore ? <Text>{`  ${e.restore}`}</Text> : null}
    </Box>
  )
}

export function PermissionsView(s: Screen) {
  const { Box, Input, Text } = s.ui
  return (
    <Box flexDirection="column">
      {typeof Input === 'function' ? <Input key="why" label="Why is a tool denied" placeholder="WebFetch" onSubmit={tool => s.act.why(tool)} /> : null}
      {s.view.why !== null ? explanation(s, s.view.why) : null}
      {s.model.rules.length === 0 ? <Text dimColor>No permission rules.</Text> : s.model.rules.map(g => byFile(s, g))}
      <Text bold>Needed but denied</Text>
      {s.model.neededError !== '' ? <Text color="error">{s.model.neededError}</Text> : null}
      {s.model.needed.length === 0 && s.model.neededError === '' ? <Text dimColor>No blocked tool found.</Text> : null}
      {s.model.needed.map(e => explanation(s, e))}
    </Box>
  )
}
