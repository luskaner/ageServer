import React from 'react'
import { Badge, Stack, Text } from '@mantine/core'
import {
  IconCertificate,
  IconCheck,
  IconDeviceGamepad2,
  IconFiles,
  IconHourglass,
  IconPuzzle,
  IconServer,
  IconSettings,
  IconX,
} from '@tabler/icons-react'
import { InfoBar, SettingCard } from '@ageserver/ui'
import { PlanRow, SessionPlan } from '../../bindings/github.com/luskaner/ageServer/gui/launcher'

interface SessionPanelProps {
  plan: SessionPlan
  error: string | null
}

/**
 * What a layer is called once it is a badge, and the word it stands for. Three
 * letters keep the badge out of the way of the value it belongs to; the word is
 * the tooltip, so the abbreviation is never the only thing said. "def" is the
 * quiet one, so the eye finds the rows that somebody actually decided.
 */
const SOURCES: Record<string, { label: string; title: string }> = {
  default: { label: 'def', title: 'default value' },
  file: { label: 'cfg', title: 'set in the configuration file' },
  env: { label: 'env', title: 'set by an environment variable' },
  flag: { label: 'arg', title: 'set by a command line argument' },
}

/**
 * The vector drawn before a section heading, keyed by the id Go puts on the
 * section. An id this map does not know draws no icon, so a section can lose
 * its picture without losing its heading. They are SVG, not a font: Windows 7
 * ships no colour emoji face, and a glyph from one would be a missing square.
 */
const SECTION_ICONS: Record<string, typeof IconSettings> = {
  files: IconFiles,
  general: IconSettings,
  certificates: IconCertificate,
  server: IconServer,
  programs: IconPuzzle,
  client: IconDeviceGamepad2,
}

const SourceBadge: React.FC<{ source: string }> = ({ source }) => {
  const entry = SOURCES[source]
  if (!entry) return null
  return (
    <Badge
      size="xs"
      radius="sm"
      variant="light"
      tt="none"
      title={entry.title}
      color={source === 'default' ? 'gray' : 'blue'}
    >
      {entry.label}
    </Badge>
  )
}

/**
 * How a tone reads: what will happen is a green tick, what will not is a red
 * cross, and a decision the launch has not taken yet is an hourglass, because
 * "automatic" alone does not say when. The colour lives in `launcher.css` so it
 * can be a different shade in each scheme, where a mid tone on white would not
 * be read.
 */
const TONES: Record<string, typeof IconCheck> = {
  yes: IconCheck,
  no: IconX,
  auto: IconHourglass,
}

const Answer: React.FC<{ value: string; tone: string }> = ({ value, tone }) => {
  const Icon = TONES[tone]
  if (!Icon) {
    return <span className="launcher-plan-value">{value}</span>
  }
  return (
    <span className="launcher-plan-value" data-tone={tone}>
      <Icon size={13} stroke={2.4} aria-hidden />
      {value}
    </span>
  )
}

/**
 * One entry of the plan: what the option decides, then the value it has and where
 * that value came from. The description and the value are two lines because a
 * card in a column is too narrow to hold both side by side without cutting one of
 * them; the description is the quiet line and the value is the one to read. The
 * badge has a line of its own at the end of the value, so it is never squeezed.
 */
const Row: React.FC<{ row: PlanRow }> = ({ row }) => (
  <div className="launcher-plan-row">
    <span className="launcher-plan-label">{row.label}</span>
    <span className="launcher-plan-tail">
      <Answer value={row.value} tone={row.tone} />
      {row.source && <SourceBadge source={row.source} />}
    </span>
  </div>
)

/**
 * Step 2: the effective configuration of this launch, as Go resolved it — the
 * files read merged with the arguments of the process — with every option shown
 * and the layer that decided it (a default, a configuration file, an
 * environment variable or a command line argument). The game is not a row: it
 * was chosen to get here. The server rows are read-only on purpose; choosing
 * another server is offered during the launch, when the search comes back
 * empty. Launch lives in the shell header.
 */
export const SessionPanel: React.FC<SessionPanelProps> = ({ plan, error }) => (
  <Stack gap="sm">
    {error && <InfoBar severity="error">{error}</InfoBar>}
    {(plan.warnings?.length ?? 0) > 0 && (
      <InfoBar severity="warning">
        <Stack gap={2}>
          {plan.warnings?.map((warning, index) => (
            <Text key={index} size="xs">
              {warning}
            </Text>
          ))}
        </Stack>
      </InfoBar>
    )}

    {(plan.sections?.length ?? 0) === 0 ? (
      <Text size="xs" c="dimmed">
        This launch has no settings to show.
      </Text>
    ) : (
      /* The number of columns is the width divided by a card the browser can
         still read, so a wide window shows three and the minimum size shows
         one. The browser also balances the columns by content. */
      <div className="launcher-plan">
        {plan.sections?.map((section) => {
          const Icon = SECTION_ICONS[section.icon]
          return (
            <SettingCard
              key={section.title}
              title={section.title}
              icon={Icon ? <Icon size={20} stroke={1.6} aria-hidden /> : undefined}
            >
              <Stack gap={0}>
                {(section.rows ?? []).map((row) => (
                  <Row key={row.label} row={row} />
                ))}
              </Stack>
            </SettingCard>
          )
        })}
      </div>
    )}
  </Stack>
)
