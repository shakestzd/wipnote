import type { EngineInterface, Register } from 'claude-code'

const crash = { deny: 'No task was saved because the task hook crashed.' }
const invalid = { deny: 'Wipnote returned an invalid result.' }

async function answer($: EngineInterface, op: string, agentId?: string, input?: unknown, id?: string) {
  const sessionId = await $.session.id()
  if (!sessionId) return { deny: 'No task was saved because the session ID is missing.' }
  const args = id !== undefined ? [id] : input === undefined ? [] : ['--stdin-json']
  const argv = ['wipnote', 'task', op, ...args, '--json']
  const options = { env: { WIPNOTE_TASK_SESSION_ID: sessionId, WIPNOTE_AGENT_ID: agentId ?? '' }, timeoutMs: 15000, stdin: JSON.stringify(input) }
  const uncertain = (reason: string) => ({
    deny: input === undefined ? reason : `${reason} The result is unknown. Run wipnote task list before trying again.`,
  })
  try {
    const response = await $.process.run(argv, options)
    if (response.exitCode !== 0) {
      const reason = response.stderr.trim().split('\n')[0] || `exit code ${response.exitCode}`
      return { deny: `Wipnote task ${op} failed (${reason}).` }
    }
    const reply = response.isStdoutTruncated ? invalid : translate(op, JSON.parse(response.stdout))
    return reply === invalid ? uncertain(invalid.deny) : reply
  } catch (error) {
    if (error instanceof SyntaxError) return uncertain(invalid.deny)
    if (/timed out|timeout/i.test(String(error))) return uncertain('Wipnote timed out.')
    return { deny: 'The wipnote command failed to run.' }
  }
}

export const register: Register = on => {
  on('tool.call', { tool: 'TaskCreate' }, async ($, { agentId, ...input }) => answer($, 'create', agentId, input)).catch(() => crash)
  on('tool.call', { tool: 'TaskUpdate' }, async ($, { agentId, ...input }) => answer($, 'update', agentId, input)).catch(() => crash)
  on('tool.call', { tool: 'TaskGet' }, async ($, e) => (typeof e.taskId === 'string' ? answer($, 'get', e.agentId, undefined, e.taskId) : invalid)).catch(
    () => crash,
  )
  on('tool.call', { tool: 'TaskList' }, async ($, e) => answer($, 'list', e.agentId)).catch(() => crash)
}

type Row = { id: string; subject: string; description: string; owner?: string; status: string; blockedBy: string[]; blocks: string[] }

function summary(row: Row) {
  const { id, subject, status, owner, blockedBy } = row
  if (typeof id !== 'string' || typeof subject !== 'string' || typeof status !== 'string' || !Array.isArray(blockedBy)) return undefined
  return { id, subject, status, ...(owner === undefined ? {} : { owner }), blockedBy }
}

function translate(op: string, value: Record<string, unknown>) {
  if (!value || typeof value !== 'object') return invalid
  if (value.noProject === true) return undefined
  if (op === 'update') {
    if (typeof value.success !== 'boolean' || typeof value.taskId !== 'string' || !Array.isArray(value.updatedFields)) return invalid
    return { result: value }
  }
  if (op === 'list') {
    if (!Array.isArray(value.tasks)) return invalid
    const tasks = value.tasks.map(summary)
    return tasks.includes(undefined) ? invalid : { result: { tasks } }
  }
  if (op === 'get' && value.task === null) return { result: { task: null } }
  const row = value.task as Row | undefined
  if (!row || typeof row.id !== 'string' || typeof row.subject !== 'string' || typeof row.description !== 'string') return invalid
  const { id, subject, description, status, blocks, blockedBy } = row
  const task = { id, subject, description }
  if (op === 'create') return { result: { task } }
  if (!summary(row) || !Array.isArray(blocks)) return invalid
  return { result: { task: { ...task, status, blocks, blockedBy } } }
}
