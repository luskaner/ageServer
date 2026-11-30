import { useCallback, useEffect, useRef, useState } from 'react'

export interface Countdown {
  /** Seconds left, which is what the bar of the button is a fraction of. */
  remaining: number
  /** Stops the wait: nothing fires, and the bar has nothing left to show. */
  cancel: () => void
}

/**
 * useCountdown runs action after the given number of seconds and reports how
 * many are left, which is what the bar of the button — or of the result screen —
 * is drawn from.
 *
 * Whether the wait can be stopped is the caller's decision, not the hook's: the
 * session step is a screen somebody may be reading, so its button carries the
 * wait and stops it when pressed; a successful result carries a Stay that stops
 * the close, and leaves the window on the result until it is closed by hand.
 *
 * What the countdown must do in either case is say so, and a bar that is only
 * CSS cannot: with prefers-reduced-motion the animation is gone and a bar sized
 * by it would be invisible while the timer still fires. The width therefore
 * comes from this state, and the stylesheet only decides whether the change
 * slides or steps.
 *
 * The action is kept in a ref so a caller that rebuilds its callback on every
 * render does not restart the wait: what the countdown measures is time, not
 * renders. The timers live in a ref for the same reason a cancel must reach
 * them: clearing state is not stopping a timeout, and a bar that says the wait
 * is over while the run starts anyway is worse than no bar at all.
 */
export function useCountdown(seconds: number, action: () => void): Countdown {
  const latest = useRef(action)
  latest.current = action
  const [remaining, setRemaining] = useState(seconds)
  const timers = useRef<{ tick?: number; fire?: number }>({})

  const clear = useCallback(() => {
    if (timers.current.tick !== undefined) window.clearInterval(timers.current.tick)
    if (timers.current.fire !== undefined) window.clearTimeout(timers.current.fire)
    timers.current = {}
  }, [])

  useEffect(() => {
    clear()
    setRemaining(seconds)
    if (seconds <= 0) return clear
    const deadline = Date.now() + seconds * 1000
    // Four reads a second: the bar is repainted once per second of what is left,
    // and the extra ticks keep the last second from rounding early.
    timers.current.tick = window.setInterval(() => {
      setRemaining(Math.max(0, Math.ceil((deadline - Date.now()) / 1000)))
    }, 250)
    timers.current.fire = window.setTimeout(() => latest.current(), seconds * 1000)
    return clear
  }, [seconds, clear])

  const cancel = useCallback(() => {
    clear()
    setRemaining(0)
  }, [clear])

  return { remaining: seconds > 0 ? remaining : 0, cancel }
}

/** percent left of a countdown, for the bar that shows it. */
export function remainingPercent(remaining: number, total: number): number {
  if (total <= 0) return 0
  return Math.max(0, Math.min(100, (remaining / total) * 100))
}
