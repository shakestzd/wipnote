import type { CopyEvent, CopyResult, RestoredCopy } from '../types'
import { editHeld, heldSpan, withoutHeld } from './cold'

/** A restored line belongs to the switch until the person changes the box. */
export function transition(copy: RestoredCopy | null, event: CopyEvent): CopyResult {
  const ended = { copy: null }
  if (event.kind === 'restore') {
    const { box, text } = event
    return heldSpan(box, text) ? { copy: { phase: 'untouched', box, text, accepted: false } } : ended
  }
  if (!copy) return ended
  if (event.kind === 'submit') {
    if (!copy.accepted || !event.composer || event.text !== copy.box) return ended
    const draft = withoutHeld(copy.box, copy.text)
    if (draft === null) return ended
    return draft === ''
      ? { ...ended, drop: 'This prompt was already sent. Press Enter to send it again.' }
      : { ...ended, draft }
  }
  // Enter can empty the box before submit. A stash looks identical until the next event.
  if (copy.phase === 'emptied') return ended
  switch (event.kind) {
    case 'clear':
      return { copy: { ...copy, phase: 'emptied' } }
    case 'change':
      return event.box === copy.box ? { copy } : ended
    case 'edit': {
      const edit = editHeld(event.edit, copy.text)
      return edit ? { ...ended, edit } : ended
    }
    case 'accepted':
      return { copy: { ...copy, accepted: true } }
    case 'end':
      return ended
  }
}

export function ownDraft(box: string, copy: RestoredCopy | null) {
  return copy?.phase === 'untouched' && copy.box === box ? withoutHeld(box, copy.text) ?? box : box
}
