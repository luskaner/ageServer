import React, { useEffect, useRef, useState } from 'react'
import { ActionIcon, Tooltip } from '@mantine/core'
import { IconCheck, IconCopy } from '@tabler/icons-react'
import { LogEntry } from '@ageserver/ui'

const GLYPHS: Record<string, string> = {
  step: '▸',
  ok: '✓',
  fail: '✗',
  fault: '✗',
  warn: '▲',
  info: '·',
  detail: '·',
  section: '—',
  plain: '',
}

function levelClass(level: string): string {
  return level in GLYPHS ? level : 'plain'
}

interface TerminalViewProps {
  entries: LogEntry[]
  running: boolean
  /** The disclosure was just opened; scroll to the newest line. */
  open: boolean
}

/**
 * The run log painted as the console would show it: a monospaced pane, one line
 * per event, with a glyph for the level the presenter gave it: the same text
 * launcher.txt holds, so a report and the window agree line by line.
 */
export const TerminalView: React.FC<TerminalViewProps> = ({ entries, running, open }) => {
  const body = useRef<HTMLDivElement>(null)

  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!open) return
    const element = body.current
    if (!element) return
    // A pane that jumps to the bottom on every line cannot be read while the run
    // talks: the scroll only follows the log when the reader is already at its
    // end, which is what "following" means.
    const atTheEnd =
      element.scrollHeight - element.scrollTop - element.clientHeight < 24
    if (!atTheEnd) return
    const scrollToBottom = () => {
      element.scrollTop = element.scrollHeight
    }
    // One frame after the collapse starts expanding: the scroll height is
    // final by then, so the pane opens on the newest line instead of the top.
    scrollToBottom()
    const frame = requestAnimationFrame(scrollToBottom)
    return () => cancelAnimationFrame(frame)
  }, [entries, running, open])

  const copy = async () => {
    const text = entries.map((entry) => entry.text).join('\n')
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      // A window whose clipboard the system refuses has nothing to say about it:
      // the text stays selectable, which is the same answer by hand.
    }
  }

  return (
    <div className="launcher-terminal">
      <div className="launcher-terminal-body" ref={body} role="log">
        {entries.length === 0 && !running ? (
          <div className="launcher-terminal-empty">No output yet.</div>
        ) : (
          entries.map((entry, index) => (
            <div
              key={index}
              className={`launcher-terminal-line launcher-terminal-line--${levelClass(entry.level)}`}
            >
              <span className="launcher-terminal-glyph" aria-hidden="true">
                {GLYPHS[levelClass(entry.level)]}
              </span>
              <span className="launcher-terminal-text">{entry.text}</span>
            </div>
          ))
        )}
      </div>
      {entries.length > 0 && (
        <Tooltip label={copied ? 'Copied' : 'Copy output'} withArrow>
          <ActionIcon
            className="launcher-terminal-copy"
            variant="subtle"
            color="gray"
            size="sm"
            aria-label="Copy output"
            onClick={() => void copy()}
          >
            {copied ? <IconCheck size={14} /> : <IconCopy size={14} />}
          </ActionIcon>
        </Tooltip>
      )}
    </div>
  )
}
