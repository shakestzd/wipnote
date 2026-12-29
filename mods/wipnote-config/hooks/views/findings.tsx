import type { Finding } from '../../types'
import type { Screen } from './shared'

function row(s: Screen, f: Finding, i: number) {
  const { Box, Button, Text } = s.ui
  const { fix } = f
  return (
    <Box key={`f${i}`} gap={1}>
      <Text color={f.level === 'error' ? 'error' : f.level === 'warn' ? 'warning' : undefined}>{`${f.level === 'tip' ? 'tip' : '!'} ${f.text}`}</Text>
      {fix !== undefined ? <Button key={fix.key} label={fix.label} onPress={() => s.act.preview(fix.file, fix.change)} /> : null}
    </Box>
  )
}

export function FindingsView(s: Screen) {
  const { Box, Text } = s.ui
  return (
    <Box flexDirection="column">
      <Text dimColor>{s.model.summary}</Text>
      {s.model.findings.length === 0 ? <Text color="success">All clear.</Text> : s.model.findings.map((f, i) => row(s, f, i))}
    </Box>
  )
}
