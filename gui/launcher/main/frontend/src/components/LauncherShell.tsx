import React, { useEffect, useState } from 'react'
import { Button, Collapse, Group, Menu, Stack, Text, UnstyledButton } from '@mantine/core'
import {
  IconAdjustmentsHorizontal,
  IconAlertTriangle,
  IconCheck,
  IconChevronDown,
  IconDeviceGamepad2,
  IconFlag3,
  IconPlayerPlay,
  IconTerminal2,
} from '@tabler/icons-react'
import { LogEntry } from '@ageserver/ui'
import { TerminalView } from './TerminalView'

/**
 * The pages of the window. The result is not one of them: a run ends inside the
 * step it ended on, and every step stays reachable so the whole launch can be
 * read back afterwards.
 */
export type LauncherStepKey = 'game' | 'session' | 'launch'

const STEPS = [
  { key: 'game', label: 'Game', icon: IconDeviceGamepad2 },
  { key: 'session', label: 'Session', icon: IconAdjustmentsHorizontal },
  { key: 'launch', label: 'Launch', icon: IconPlayerPlay },
] as const

/** One page under "Launch": what the run did, in the order it did it. A step the
 * launch did not need is not a page and is not sent. */
export interface LaunchPage {
  id: string
  label: string
  hint: string
  state: string
}

interface LauncherShellProps {
  active: LauncherStepKey
  title: string
  actions?: React.ReactNode
  /** The way into the configuration editor, next to the page's own actions. */
  configuration?: React.ReactNode
  entries: LogEntry[]
  /**
   * A run in flight holds the rail on the page it is on: a page of the launch
   * opens once it has ended, which is when reading the run back is what a click
   * on it is for.
   */
  running?: boolean
  /** Opens the terminal without a click, which a failed run asks for. */
  detailsOpen?: boolean
  /** The build the window is, so a bug report says which one produced it. */
  version?: string
  /** The pages of the launch, once a run has planned them. */
  launchPages?: LaunchPage[]
  /** The page of the launch being read. */
  activeLaunch?: string
  onSelectLaunch?: (id: string) => void
  /** Opens one of the window's steps from the rail. The current step never calls it. */
  onSelectStep?: (key: LauncherStepKey) => void
  /**
   * The steps the rail may open. A step left out, or set to false, is somewhere
   * the window cannot go right now: it is drawn as text, with no pointer and no
   * hover, so it never suggests a click that would do nothing.
   */
  navigable?: Partial<Record<LauncherStepKey, boolean>>
  children: React.ReactNode
}

/**
 * The frame of the window: the pages on the left, the current one on the right,
 * and the run's terminal behind one disclosure at the bottom.
 *
 * "Launch" is a page of its own and a group: each action of the run is a page
 * under it, with the mark of what happened to it, and any of them can be opened
 * again once the run is over. The rail is navigation now, so nothing here is
 * painted as progress.
 *
 * A narrow window turns the rail into a strip, where a list of the run's pages
 * does not fit: there the same pages are one line naming the current one and a
 * menu that carries all of them with their marks.
 */
export const LauncherShell: React.FC<LauncherShellProps> = ({
  active,
  title,
  actions,
  configuration,
  entries,
  running = false,
  detailsOpen = false,
  version,
  launchPages,
  activeLaunch,
  onSelectLaunch,
  onSelectStep,
  navigable,
  children,
}) => {
  // The terminal is one state of the shell, and the shell outlives a change of
  // page: a page that asks for the terminal to be open (a failed run) opens it
  // even when the previous page had it closed.
  const [details, setDetails] = useState(detailsOpen)
  useEffect(() => {
    if (detailsOpen) setDetails(true)
  }, [detailsOpen])
  const current = STEPS.find((step) => step.key === active) ?? STEPS[0]
  const CurrentIcon = current.icon
  const withDetails = entries.length > 0 || running

  const pages = launchPages ?? []
  const currentIndex = pages.findIndex((page) => page.id === activeLaunch)
  const currentPage = currentIndex >= 0 ? pages[currentIndex] : undefined

  return (
    <div className="launcher-shell">
      <aside className="launcher-rail">
        <Stack gap={0} className="launcher-brand">
          <Text size="sm" fw={700} lh={1.1}>
            ageServer
          </Text>
          <Text size="xs" c="dimmed" lh={1.2}>
            Launcher
          </Text>
        </Stack>

        <nav className="launcher-nav">
          {STEPS.map((step) => {
            const Icon = step.icon
            const isActive = step.key === active
            const isGroup = step.key === 'launch'
            // The step being shown is where the window already is, and the rail
            // cannot open one it is not allowed to: both are text, not targets.
            const isOpenable = !isActive && (navigable?.[step.key] ?? false)
            const className = [
              'launcher-nav-item',
              isActive ? 'launcher-nav-item--active' : '',
              isOpenable ? 'launcher-nav-item--link' : 'launcher-nav-item--static',
            ]
              .filter(Boolean)
              .join(' ')
            const body = (
              <>
                <span className="launcher-nav-icon">
                  <Icon size={18} stroke={1.7} />
                </span>
                <span className="launcher-nav-label">{step.label}</span>
              </>
            )
            return (
              <div key={step.key} className="launcher-nav-group">
                {isOpenable ? (
                  <UnstyledButton
                    className={className}
                    onClick={() => onSelectStep?.(step.key)}
                  >
                    {body}
                  </UnstyledButton>
                ) : (
                  <div
                    className={className}
                    aria-current={isActive ? 'page' : undefined}
                    aria-disabled={isActive ? undefined : true}
                  >
                    {body}
                  </div>
                )}
                {isGroup && (launchPages?.length ?? 0) > 0 && (
                  <ol className="launcher-nav-sub">
                    {launchPages?.map((page) => {
                      // A page the run has not reached has nothing to show, and
                      // the page being read is already where the window is: both
                      // are lines of text, with no pointer and no hover. A run in
                      // flight holds every page it is not on, so nothing moves the
                      // window away from work still happening.
                      const isCurrent = page.id === activeLaunch
                      const openable = !running && page.state !== 'pending' && !isCurrent
                      const className = `launcher-nav-sub-item is-${page.state}${
                        isCurrent ? ' launcher-nav-sub-item--active' : ''
                      }${
                        openable
                          ? ' launcher-nav-sub-item--link'
                          : page.state === 'pending'
                            ? ' launcher-nav-sub-item--locked'
                            : ' launcher-nav-sub-item--current'
                      }`
                      const body = (
                        <>
                          <span className="launcher-nav-sub-mark" aria-hidden>
                            <SubMark state={page.state} />
                          </span>
                          <span className="launcher-nav-sub-label">{page.label}</span>
                        </>
                      )
                      return (
                        <li key={page.id}>
                          {openable ? (
                            <UnstyledButton
                              className={className}
                              aria-current={page.id === activeLaunch ? 'page' : undefined}
                              onClick={() => onSelectLaunch?.(page.id)}
                            >
                              {body}
                            </UnstyledButton>
                          ) : (
                            <span className={className} aria-disabled="true">
                              {body}
                            </span>
                          )}
                        </li>
                      )
                    })}
                  </ol>
                )}
              </div>
            )
          })}
        </nav>

        {/* The rail as a strip: the current page in words, and every page of the
            run behind one button. The marks are the same as the vertical list's,
            so a page reads the same however it is reached. */}
        {pages.length > 0 && (
          <div className="launcher-compact">
            <div className="launcher-compact-summary">
              <b>{currentPage ? `Page ${currentIndex + 1} of ${pages.length}` : `${pages.length} pages`}</b>
              <span>{currentPage?.label ?? 'Launch'}</span>
            </div>
            <Menu position="bottom-end" width={280} withinPortal>
              <Menu.Target>
                <Button
                  size="compact-sm"
                  variant="light"
                  rightSection={<IconChevronDown size={14} stroke={1.8} />}
                >
                  All {pages.length} pages
                </Button>
              </Menu.Target>
              <Menu.Dropdown>
                {pages.map((page) => (
                  <Menu.Item
                    key={page.id}
                    disabled={running || page.state === 'pending' || page.id === activeLaunch}
                    aria-current={page.id === activeLaunch ? 'step' : undefined}
                    className="launcher-compact-item"
                    leftSection={
                      <span className={`launcher-compact-mark is-${page.state}`}>
                        <SubMark state={page.state} />
                      </span>
                    }
                    onClick={() => onSelectLaunch?.(page.id)}
                  >
                    {page.label}
                  </Menu.Item>
                ))}
              </Menu.Dropdown>
            </Menu>
          </div>
        )}

        {version && (
          <div className="launcher-rail-footer">
            <Text size="xs" c="dimmed">
              {version}
            </Text>
          </div>
        )}
      </aside>

      <main className="launcher-main">
        <header className="launcher-main-header">
          <span className="launcher-main-icon" aria-hidden="true">
            <CurrentIcon size={22} stroke={1.7} />
          </span>
          <Stack gap={2} style={{ flex: 1, minWidth: 0 }}>
            <Text className="launcher-main-title">{title}</Text>
          </Stack>
          {(actions || configuration) && (
            <Group gap="sm" wrap="nowrap" className="launcher-main-actions">
              {actions}
              {configuration}
            </Group>
          )}
        </header>

        <div className="launcher-main-body">{children}</div>

        {withDetails && (
          <div className="launcher-details">
            <UnstyledButton
              className="launcher-details-toggle"
              onClick={() => setDetails((open) => !open)}
              aria-expanded={details}
            >
              <IconTerminal2 size={14} stroke={1.8} />
              <span>{details ? 'Hide terminal output' : 'Show terminal output'}</span>
              <IconChevronDown
                size={14}
                stroke={1.8}
                className={
                  details ? 'launcher-details-chevron launcher-details-chevron--open' : 'launcher-details-chevron'
                }
              />
            </UnstyledButton>
            <Collapse expanded={details}>
              <TerminalView entries={entries} running={running} open={details} />
            </Collapse>
          </div>
        )}
      </main>
    </div>
  )
}

/** The mark of one launch page: what happened to it, in three shapes. */
const SubMark: React.FC<{ state: string }> = ({ state }) => {
  switch (state) {
    case 'done':
      return <IconCheck size={11} stroke={3} />
    case 'failed':
      return <IconAlertTriangle size={11} stroke={2.6} />
    case 'active':
      return <IconFlag3 size={11} stroke={2.6} />
    default:
      return null
  }
}
