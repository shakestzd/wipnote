// Session and folder changes share one tracker on session.end and the one-second tick.
export type SwapState = {
  seen?: string
}

export function swapStarted(s: SwapState, place: string | undefined): void {
  if (place !== undefined) s.seen = place
}

export function swapSeen(s: SwapState, place: string | undefined): boolean {
  if (place === undefined || place === s.seen) return false
  const isFirst = s.seen === undefined
  s.seen = place
  return !isFirst
}
