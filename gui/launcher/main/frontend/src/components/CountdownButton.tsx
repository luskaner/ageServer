import React from 'react'
import { Button } from '@mantine/core'
import { remainingPercent } from '../useCountdown'

interface CountdownButtonProps {
  /** Seconds left of the wait the button is the cancel of. */
  remaining: number
  /** The whole wait, which is what the bar is a fraction of. */
  total: number
  /** What the button says while the wait runs: pressing it stops the wait. */
  waitingLabel: string
  waitingIcon: React.ReactNode
  /**
   * What the button says once there is no wait left. A button whose wait, once
   * stopped, leaves it with nothing to do (the Stay of a close) omits these and
   * keeps the words and the icon of the wait.
   */
  idleLabel?: string
  idleIcon?: React.ReactNode
  /** Starts the action, when there is no wait left to stop. */
  onClick: () => void
  /** Cancels the wait, keeping what the wait was going to do undecided. */
  onStop: () => void
}

/**
 * The one button of a wait, in the shape the wait gives it.
 *
 * A window that was left alone decides on its own after a countdown, so the last
 * step is not a screen somebody has to come back to. While that wait runs the
 * button is its cancel: the seconds it has left and a bar emptying behind them,
 * so pressing it is the decision not to be carried to the action. Once the wait
 * is stopped — or there never was one — the button is the action itself, and the
 * decision is taken by hand.
 *
 * The session's Launch and the result's Stay are the same shape: a wait the
 * window armed and the button carries, which is why they share the styling and
 * this component.
 */
export const CountdownButton: React.FC<CountdownButtonProps> = ({
  remaining,
  total,
  waitingLabel,
  waitingIcon,
  idleLabel,
  idleIcon,
  onClick,
  onStop,
}) => {
  const waiting = remaining > 0
  const label = waiting || idleLabel === undefined ? waitingLabel : idleLabel
  const icon = waiting || idleIcon === undefined ? waitingIcon : idleIcon
  return (
    <Button
      className="launcher-launch"
      color={waiting ? 'red' : undefined}
      variant={waiting ? 'light' : undefined}
      leftSection={icon}
      onClick={waiting ? onStop : onClick}
    >
      <span
        className="launcher-launch-countdown"
        style={{ width: `${remainingPercent(remaining, total)}%` }}
        aria-hidden="true"
      />
      <span className="launcher-launch-label">{label}</span>
      {waiting && <span className="launcher-launch-seconds">{remaining} s</span>}
    </Button>
  )
}
