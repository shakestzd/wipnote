import type { EngineInterface, On, ProcessRunInit } from 'claude-code'
import { expect, test } from 'claude-code/testing'
import { register } from '../hooks/register'

type Reply = { result?: unknown; deny?: string }
type Handler = ($: EngineInterface, input: unknown) => Promise<Reply>
type Run = (args: string[], options: ProcessRunInit) => Promise<unknown>

// Capture the actual catch handler too. Without one Claude runs its own tool on a rejection.
function call(tool: string, input: unknown, run: Run, crash = false) {
  const engine = {
    session: {
      id: async () => {
        if (crash) throw new Error('session failed')
        return 'session'
      },
    },
    process: { run },
  } as unknown as EngineInterface
  const handlers = new Map<string, () => Promise<Reply>>()
  const on = (_event: string, filter: { tool: string }, handle: Handler) => ({
    catch: (fail: () => Reply) => handlers.set(filter.tool, () => handle(engine, input).catch(fail)),
  })
  register(on as unknown as On, {} as never)
  const handler = handlers.get(tool)
  if (!handler) throw new Error(`missing handler or catch for ${tool}`)
  return handler()
}

const cases = [
  {
    tool: 'TaskCreate',
    args: ['create', '--stdin-json'],
    input: { subject: 'read', description: 'a\n"b"' },
    result: { task: { id: 'a', subject: 'read', description: 'a\n"b"' } },
  },
  {
    tool: 'TaskUpdate',
    args: ['update', '--stdin-json'],
    input: { taskId: 'a', status: 'completed' },
    result: { success: true, taskId: 'a', updatedFields: ['status'] },
  },
  {
    tool: 'TaskGet',
    args: ['get', 'a'],
    input: { taskId: 'a' },
    result: { task: { id: 'a', subject: 'read', description: 'details', status: 'pending', blocks: [], blockedBy: [] } },
  },
  { tool: 'TaskList', args: ['list'], input: {}, result: { tasks: [{ id: 'a', subject: 'read', status: 'pending', blockedBy: [] }] } },
]
for (const { tool, args, input, result } of cases) {
  test(`${tool} uses the session and the store`, async () => {
    const reply = await call(tool, { ...input, agentId: 'child' }, async (argv, opts) => {
      expect(argv).toEqual(['wipnote', 'task', ...args, '--json'])
      expect(opts.env?.WIPNOTE_TASK_SESSION_ID).toBe('session')
      expect(opts.env?.WIPNOTE_AGENT_ID).toBe('child')
      expect(opts.stdin).toBe(args.includes('--stdin-json') ? JSON.stringify(input) : undefined)
      expect((opts.timeoutMs ?? 0) > 0).toBe(true)
      return { exitCode: 0, stdout: JSON.stringify(result), stderr: '' }
    })
    expect(reply).toEqual({ result })
  })
  for (const reason of ['failed', 'timed out', 'crashed', 'invalid']) {
    test(`${tool} denies when ${reason}`, async () => {
      const reply = await call(
        tool,
        input,
        async () => {
          if (reason === 'timed out') throw new Error('timed out')
          return { exitCode: reason === 'failed' ? 1 : 0, stdout: '{}', stderr: 'store unavailable' }
        },
        reason === 'crashed',
      )
      if (args.includes('--stdin-json') && ['invalid', 'timed out'].includes(reason)) {
        expect(reply.deny).toContain('unknown')
        expect(reply.deny).toContain('list')
      }
      expect(reply.deny).toContain(reason)
    })
  }
}

test('TaskList only returns summary fields', async () => {
  const summary = { id: 'a', subject: 'read', owner: 'Lee', status: 'pending', blockedBy: [] }
  const reply = await call('TaskList', {}, async () => ({
    exitCode: 0,
    stdout: JSON.stringify({ tasks: [{ ...summary, description: 'private details', blocks: [] }] }),
  }))
  expect(reply).toEqual({ result: { tasks: [summary] } })
})
test('TaskGet returns null for a missing step', async () => {
  const reply = await call('TaskGet', { taskId: 'a' }, async () => ({ exitCode: 0, stdout: '{"task":null}' }))
  expect(reply).toEqual({ result: { task: null } })
})
test('TaskCreate only returns the saved fields', async () => {
  const task = { id: 'a', subject: 'saved', description: 'detail' }
  const reply = await call('TaskCreate', task, async () => ({
    exitCode: 0,
    stdout: JSON.stringify({ task: { ...task, status: 'pending', blocks: [], blockedBy: [] } }),
  }))
  expect(reply).toEqual({ result: { task } })
})
test('TaskGet rejects an incomplete response', async () => {
  const reply = await call('TaskGet', { taskId: 'a' }, async () => ({ exitCode: 0, stdout: '{"task":{"id":"a","subject":"read"}}' }))
  expect(reply.deny).toContain('invalid')
})

test('TaskGet rejects a missing ID before running the command', async () => {
  const reply = await call('TaskGet', {}, async () => {
    throw new Error('unexpected command')
  })
  expect(reply.deny).toContain('invalid')
})

for (const { tool, input, args } of cases) {
  test(`${tool} handles unreadable output`, async () => {
    for (const stdout of ['{', '{}']) {
      const reply = await call(tool, input, async () => ({ exitCode: 0, stdout, isStdoutTruncated: stdout === '{}' }))
      if (args.includes('--stdin-json')) {
        expect(reply.deny).toContain('unknown')
        expect(reply.deny).toContain('list')
      } else {
        expect(reply.deny).toContain('invalid')
      }
    }
  })
}

test('Claude handles calls outside a project', async () => {
  for (const { tool, input } of cases) {
    const reply = await call(tool, input, async () => ({ exitCode: 0, stdout: '{"noProject":true}', stderr: '' }))
    expect(reply).toBe(undefined)
  }
})
