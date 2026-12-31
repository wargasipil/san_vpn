// The on-demand idle time as typed in Settings. The Go side checks the same
// rule (core.MinIdleSeconds): 0 stays connected, otherwise at least 30 s.
export const minIdleSeconds = 30

export type IdleCheck = { ok: true; seconds: number } | { ok: false; problem: 'whole' | 'min' }

export function checkIdle(text: string): IdleCheck {
  const s = text.trim()
  if (!/^\d+$/.test(s)) return { ok: false, problem: 'whole' }
  const seconds = Number(s)
  if (seconds > 0 && seconds < minIdleSeconds) return { ok: false, problem: 'min' }
  return { ok: true, seconds }
}
