import type { Limit } from '../types'

const TEN_MINUTES = 10 * 60_000

/**
 * Reserves the attempt before the process starts, so a failing CLI runs once in
 * ten minutes. Only a stored reading counts as sent.
 */
export function usageRecorder() {
  const last = new Map<string, { at: number; body?: string }>()
  return async (
    session: string | undefined | Promise<string | undefined>,
    time: number | Promise<number>,
    limits: readonly Limit[],
    send: (stdin: string) => Promise<{ exitCode: number | null }>,
  ) => {
    try {
      const [id, at] = await Promise.all([session, time])
      if (!id || !limits.length) return
      const previous = last.get(id)
      if (previous && at - previous.at < TEN_MINUTES) return
      const body = JSON.stringify(limits)
      if (body === previous?.body) return
      const attempt = { at, body: previous?.body }
      last.set(id, attempt)
      if ((await send(body)).exitCode === 0) attempt.body = body
    } catch {
      // Recording is optional. Keep the prompt responsive when the CLI is unavailable.
    }
  }
}

export const recordUsage = usageRecorder()
