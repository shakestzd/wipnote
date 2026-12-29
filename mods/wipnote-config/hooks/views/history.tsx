import { short } from '../model'
import { clip, type Screen } from './shared'

export function HistoryView(s: Screen) {
  const { Box, Button, Code, Text } = s.ui
  const { file, versions, version, diff } = s.view
  return (
    <Box flexDirection="column">
      <Text bold>{file === null ? 'All files' : short(file, s.model.home)}</Text>
      {file === null ? <Text dimColor>Select a file in Files to roll it back.</Text> : null}
      {!s.isPending && version !== null && diff !== '' ? <Code source={clip(diff)} format="diff" /> : null}
      {version !== null && diff === '' ? <Text dimColor>No difference from this version.</Text> : null}
      {version !== null && file !== null ? <Button key="rollback" label="Roll back" onPress={() => s.act.rollback(version, file)} /> : null}
      {versions.length === 0 ? <Text dimColor>No saved versions yet.</Text> : null}
      {versions.map(v => (
        <Button
          key={`version:${v.id}`}
          label={`${v.id === version ? '› ' : ''}${v.id.slice(0, 8)} ${v.time} ${v.source} ${v.message}`}
          onPress={() => s.act.version(v.id)}
        />
      ))}
    </Box>
  )
}
