import type { FileRow } from '../../types'
import { short } from '../model'
import { clip, type Screen } from './shared'

const LANGUAGE: Record<string, string> = { json: 'json', markdown: 'markdown', script: 'bash' }

function row(s: Screen, f: FileRow) {
  const { Box, Button, Text } = s.ui
  const marks = [f.format, f.writer, f.tracked ? 'tracked' : ''].filter(Boolean).join(' · ')
  return (
    <Box key={`r:${f.path}`} flexDirection="column">
      <Button key={`file:${f.path}`} label={`${s.view.file === f.path ? '› ' : ''}${short(f.path, s.model.home)}`} onPress={() => s.act.select(f.path)} />
      <Text dimColor>{`  ${marks}`}</Text>
      {f.error !== undefined ? <Text color="error">{`  ${f.error}`}</Text> : null}
    </Box>
  )
}

function selected(s: Screen, f: FileRow) {
  const { Box, Button, Code, Input, Text } = s.ui
  const isJson = f.format === 'json' && ['settings', 'state', 'mcp'].includes(f.kind)
  return (
    <Box flexDirection="column">
      <Text bold>{short(f.path, s.model.home)}</Text>
      <Code source={clip(s.view.content)} language={LANGUAGE[f.format]} />
      {f.format !== 'json' ? <Button key="edit" label="Edit" onPress={() => s.act.edit(f.path)} /> : null}
      {isJson && typeof Input === 'function' ? (
        <Input key="change" label="Change one key" placeholder='set permissions.defaultMode "auto"' onSubmit={line => s.act.type(line)} />
      ) : null}
    </Box>
  )
}

export function FilesView(s: Screen) {
  const { Box, Text } = s.ui
  const file = s.model.files.find(f => f.path === s.view.file)
  return (
    <Box flexDirection="column">
      {file !== undefined ? selected(s, file) : null}
      {(['user', 'project'] as const).map(scope => (
        <Box key={scope} flexDirection="column">
          <Text bold>{scope === 'user' ? 'User' : 'Project'}</Text>
          {s.model.files.filter(f => f.scope === scope).map(f => row(s, f))}
        </Box>
      ))}
    </Box>
  )
}
