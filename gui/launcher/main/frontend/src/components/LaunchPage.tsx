import React from 'react'
import { Button, Group, Loader, Stack, Table, Text, TextInput, Title, Tooltip } from '@mantine/core'
import { InfoBar } from '@ageserver/ui'
import {
  Answer,
  AnswerResult,
  MissingKind,
  RevertKind,
  RevertOutcome,
  StartOutcome,
} from '../../bindings/github.com/luskaner/ageServer/gui/launcher'

/**
 * What a failure's buttons ask for, and the only answers the result screen has:
 * both paths of the same pick, and the two server decisions. Every one of them is
 * a flag of the run that follows, never a change to the configuration.
 */
export type RecoverAction = 'again' | 'pick' | 'server' | 'search'

/** One action of the launch, as the backend planned it. */
export interface LaunchStep {
  id: string
  label: string
  /** What the step does, for a reader who does not know the phase by name. */
  hint: string
  /** 'pending' | 'active' | 'done' | 'skipped' | 'failed' */
  state: string
  /**
   * What the step did, in the run's own words ("Game found on Steam."). Empty
   * for a step that has not spoken yet.
   */
  note: string
}

/** One address of a server, with the hostnames that resolve to it. */
export interface ServerAddress {
  ip: string
  hosts?: string[] | null
}

/** One server the search has found, as the table offers it. */
export interface ServerRow {
  description: string
  label: string
  /** The server's own id: the row's identity when its best address changes. */
  id: string
  /** The preferred address: the one the run will connect to. */
  ip: string
  /** Every address of the server, the preferred one first. */
  addresses?: ServerAddress[] | null
  hosts?: string[] | null
  version: string
  latencyMs: number
  safe: string
}

/** One button of a question, with the id the answer carries back. */
export interface PromptAction {
  id: string
  label: string
}

/** What the run is waiting on: the question and the answers it accepts. */
export interface PromptRequest {
  id: string
  kind: string
  text: string
  servers?: ServerRow[] | null
  /** The rows may still grow: the search keeps running while the question waits. */
  searching?: boolean
  actions?: PromptAction[] | null
  needsHost?: boolean
}

interface LaunchPageProps {
  /** The id of the page being read. */
  id: string
  label: string
  hint: string
  state: string
  /** What the step did, in the run's own words. */
  note: string
  /** The question the run is waiting on, when this page is the one that asks it. */
  prompt: PromptRequest | null
  /** Takes the answer, and the host or address it connects to when it names one. */
  onAnswer: (answer: Answer, connecting?: string) => Promise<AnswerResult> | void
  outcome: StartOutcome | null
  running: boolean
  onRecover?: (action: RecoverAction) => void
  /** Opens the configuration editor at the setting the failure names. */
  onConfigure?: () => void
  onRevert?: (kind: RevertKind) => void
  revert?: RevertOutcome | null
  reverting?: boolean
  /** What the run is doing right now, while this page is the one in progress. */
  activity?: string
}

/**
 * The page of one action of the launch.
 *
 * A question is part of its page instead of a window over everything: the servers
 * a search found are a table to pick a row from, and the decisions are the
 * buttons under it. Nothing here blocks the rest of the window, so a step stays
 * readable after the run is over.
 */
export const LaunchPage: React.FC<LaunchPageProps> = ({
  id,
  label,
  hint,
  state,
  note,
  prompt,
  onAnswer,
  outcome,
  running,
  onRecover,
  onConfigure,
  onRevert,
  revert,
  reverting,
  activity,
}) => {
  const failed = state === 'failed'
  const failure = outcome !== null && !outcome.ok ? outcome : null
  return (
    <Stack gap="sm" className="launcher-launch-page">
      {/* A step in progress says it is working, with a spinner and the run's own
          sentence beside it. None of these steps has a length to report, so a
          bar here would be an invented one. The server page draws the same
          spinner inside its question, above the list the search grows. */}
      {running && state === 'active' && id !== 'server' && (
        <div className="launcher-step-running">
          <Loader size={18} aria-label="Working" />
          <Text size="xs" c="dimmed" className="launcher-step-running-text">
            {activity || 'Working\u2026'}
          </Text>
        </div>
      )}

      {/* The step in progress also says what it is doing above the question it is
          filling, so the question's actions can be the last thing on the page.
          The spinner's line already says it everywhere else. */}
      {running && state === 'active' && activity && !prompt && id === 'server' && (
        <Text size="xs" c="dimmed">
          {activity}
        </Text>
      )}

      {prompt && <Question prompt={prompt} onAnswer={onAnswer} />}

      {/* A step that is over says what it did, which is the sentence the run
          ended it with; while it is running, the line above already says it. */}
      {!prompt && note && !failed && !(running && state === 'active' && activity) && (
        <Text className="launcher-note">{note}</Text>
      )}

      {!prompt && !note && state === 'done' && (
        <Text size="xs" c="dimmed">
          Done.
        </Text>
      )}

      {!prompt && !note && state === 'pending' && (
        <Text size="xs" c="dimmed">
          Not reached {running ? 'yet' : 'by this launch'}.
        </Text>
      )}

      {/* A failure belongs to the launch, not to the step that happens to be
          anchored: a phase no planned step owns leaves no page in state
          "failed", and a window with only an error bar and Esc is a dead end.
          Its sentence and every action the outcome offers are painted here
          whether or not this page is the one that failed. */}
      {failure && (
        <Stack gap="sm">
          {failure.message && <InfoBar severity="error">{failure.message}</InfoBar>}
          {revert && (
            <InfoBar severity={revert.ok ? 'info' : 'error'}>{revert.message}</InfoBar>
          )}
          <FailureActions
            outcome={failure}
            onRecover={onRecover}
            onConfigure={onConfigure}
            onRevert={onRevert}
            reverting={reverting}
          />
        </Stack>
      )}
    </Stack>
  )
}

/** The recovery a failure leaves: a missing thing to find again and a part of the
 * machine to put back. The way back to the session is the header action, where
 * the session keeps its own way back to the picker.
 *
 * Every button here changes this run and nothing else — the run's own flags — so
 * the group carries the sentence of what the configuration keeps instead. A
 * window that said nothing would read as a window that fixed a file, and the same
 * failure would come back next time with no explanation. */
const FailureActions: React.FC<{
  outcome: StartOutcome
  onRecover?: (action: RecoverAction) => void
  onConfigure?: () => void
  onRevert?: (kind: RevertKind) => void
  reverting?: boolean
}> = ({ outcome, onRecover, onConfigure, onRevert, reverting }) => {
  const missing = outcome.missing?.[0] ?? null
  return (
    <Stack gap="xs">
      <Group gap="sm">
        {missing && isPathKind(missing.kind) && (
          <>
            {/* Only a value that came from auto/steam/… has a derivation left to
                retry: a path that does not exist is not searched for again. */}
            {missing.keyword && (
              <Button variant="light" onClick={() => onRecover?.('again')}>
                Search again
              </Button>
            )}
            <Button variant="subtle" onClick={() => onRecover?.('pick')}>
              Enter the path
            </Button>
          </>
        )}
        {missing?.kind === MissingKind.MissingServer && (
          <Button variant="light" onClick={() => onRecover?.('server')}>
            Start a server for this run
          </Button>
        )}
        {outcome.configuration && onConfigure && (
          <Button variant="light" onClick={onConfigure}>
            Open configuration
          </Button>
        )}
        {missing?.kind === MissingKind.MissingServerHost && (
          <Button variant="light" onClick={() => onRecover?.('search')}>
            Search for another server
          </Button>
        )}
        {revertableKinds(outcome, reverting).map((kind) => (
          <Button key={kind} variant="light" onClick={() => onRevert?.(kind)} loading={reverting}>
            {revertLabel(kind)}
          </Button>
        ))}
      </Group>
      {missing?.ephemeral && (
        <Text size="xs" c="dimmed">
          {missing.ephemeral}
        </Text>
      )}
    </Stack>
  )
}

/** A host label as RFC 1123 allows it: letters, digits and hyphens, not starting
 * or ending with a hyphen, and at most 63 characters. */
const HOST_LABEL = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/

/**
 * hostProblem mirrors the backend's check of a host typed by hand, so the
 * obvious mistakes are answered next to the field instead of after a round trip.
 * The backend still validates: the run is what resolves the name, and the window
 * has to be able to trust that what it accepted is what the run uses.
 */
function hostProblem(text: string): string {
  const host = text.trim()
  if (host === '') return 'The server host is empty.'
  if (host.includes(':')) {
    return 'Only a host or an IPv4 address is supported, not an IPv6 address.'
  }
  const name = host.endsWith('.') ? host.slice(0, -1) : host
  const labels = name.split('.')
  if (name.length === 0 || name.length > 253 || !labels.every((label) => HOST_LABEL.test(label))) {
    return 'That is not a host name or an IPv4 address.'
  }
  return ''
}

/** The reason of a refusal, and whether it is about the host field: the question
 * keeps the field, so the reason belongs under it. */
interface Refusal {
  text: string
  host: boolean
}

/**
 * The addresses the run will not connect to, with the hostnames that resolve to
 * each: the body of the tooltip the used address carries. One line per address,
 * so a server with several interfaces is read as a short list.
 */
const AlternateAddresses: React.FC<{ addresses: ServerAddress[] }> = ({ addresses }) => (
  <div className="launcher-server-alternates">
    {addresses.map((address) => (
      <div className="launcher-server-alternate" key={address.ip}>
        <span className="launcher-server-ip">{address.ip}</span>
        {(address.hosts ?? []).map((host) => (
          <span className="launcher-server-alternate-host" key={host}>
            {host}
          </span>
        ))}
      </div>
    ))}
  </div>
)

/**
 * The one address the run will connect to, with its hostnames beside it on the
 * same line. The server's other interfaces are the tooltip of that line instead
 * of more lines under it, so a local server answering from a loopback, a LAN and
 * a virtual interface at once still takes one row of the list.
 */
const ServerAddresses: React.FC<{ server: ServerRow }> = ({ server }) => {
  const addresses: ServerAddress[] =
    server.addresses && server.addresses.length > 0
      ? server.addresses
      : [{ ip: server.ip, hosts: server.hosts }]
  const preferred = addresses.find((address) => address.ip === server.ip) ?? addresses[0]
  const alternates = addresses.filter((address) => address.ip !== preferred.ip)
  const hosts = preferred.hosts ?? []
  const line = (
    <div
      className={
        alternates.length > 0
          ? 'launcher-server-address-line launcher-server-address-line--more'
          : 'launcher-server-address-line'
      }
    >
      <Text size="xs" className="launcher-server-ip" fw={600}>
        {preferred.ip}
      </Text>
      {hosts.length > 0 && (
        <Text component="span" size="xs" c="dimmed" className="launcher-server-hosts">
          {hosts.join(', ')}
        </Text>
      )}
      <Text component="span" size="xs" c="dimmed" className="launcher-server-used">
        used
      </Text>
      {alternates.length > 0 && (
        <Text component="span" size="xs" c="dimmed" className="launcher-server-more">
          +{alternates.length}
        </Text>
      )}
    </div>
  )
  if (alternates.length === 0) return line
  return (
    <Tooltip
      label={<AlternateAddresses addresses={alternates} />}
      multiline
      withArrow
      position="top-start"
      openDelay={200}
      maw={360}
    >
      {line}
    </Tooltip>
  )
}

/** The question of the run, drawn as part of its page. */
const Question: React.FC<{
  prompt: PromptRequest
  onAnswer: (answer: Answer, connecting?: string) => Promise<AnswerResult> | void
}> = ({ prompt, onAnswer }) => {
  const [host, setHost] = React.useState('')
  const [refusal, setRefusal] = React.useState<Refusal | null>(null)
  const hostErrorId = React.useId()

  // A new question is a new field. A repaint of the same one (the search adds a
  // row) keeps both the text and its reason.
  React.useEffect(() => {
    setHost('')
    setRefusal(null)
  }, [prompt.id])

  // An answer that names a host or a server also says which one it is connecting
  // to, so the window can say the connection while the run reaches it.
  const submit = (answer: Answer, aboutHost = false, connecting?: string) => {
    void Promise.resolve(onAnswer(answer, connecting)).then((result) => {
      if (result && !result.accepted) {
        setRefusal({ text: result.reason || 'The question did not take that answer.', host: aboutHost })
      } else {
        setRefusal(null)
      }
    })
  }

  if (prompt.kind === 'selectServer') {
    const servers = prompt.servers ?? []
    const actions = prompt.actions ?? []
    const hostAction = actions.find((action) => action.id === 'host')
    const submitHost = () => {
      const problem = hostProblem(host)
      if (problem) {
        setRefusal({ text: problem, host: true })
        return
      }
      submit({ action: hostAction ? hostAction.id : 'host', text: host } as Answer, true, host.trim())
    }
    return (
      <Stack gap="xs" className="launcher-question">
        <Title order={5} size="sm">
          {prompt.text}
        </Title>
        {/* The search is progress without a length, so it says so the way every
            other running step does: a spinner and a sentence, above the list it
            keeps growing. */}
        {prompt.searching && (
          <div className="launcher-step-running">
            <Loader size={18} aria-label="Searching for servers" />
            <Text size="xs" c="dimmed" className="launcher-step-running-text">
              Searching for servers…
            </Text>
          </div>
        )}
        {/* Above the breakpoint the rows are a table, because the addresses and
            latencies are compared down a column. Below it the table would cut
            the "Use" column off and make the body scroll sideways, so the same
            rows are cards that fit the width. The list scrolls on its own, so
            the answers below stay put instead of covering the last row. */}
        <div className="launcher-question-list">
        <Table className="launcher-servers launcher-servers-table" highlightOnHover withTableBorder>
          <Table.Thead>
            <Table.Tr>
              <Table.Th w={34}>#</Table.Th>
              <Table.Th>Addresses / hostnames</Table.Th>
              <Table.Th w={90}>Version</Table.Th>
              <Table.Th w={80}>Latency</Table.Th>
              <Table.Th w={74} />
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {servers.map((server, index) => (
              <Table.Tr key={server.id || server.ip}>
                <Table.Td>
                  <Text size="xs" c="dimmed">
                    {index + 1}
                  </Text>
                </Table.Td>
                <Table.Td>
                  <ServerAddresses server={server} />
                </Table.Td>
                <Table.Td>
                  <Text size="xs">{server.version || 'unknown'}</Text>
                </Table.Td>
                <Table.Td>
                  <Text size="xs" className="launcher-server-ip">
                    {server.latencyMs} ms
                  </Text>
                </Table.Td>
                <Table.Td>
                  <Button
                    size="compact-sm"
                    variant="light"
                    onClick={() => submit({ key: server.id || server.ip } as Answer, false, server.ip)}
                  >
                    Use
                  </Button>
                </Table.Td>
              </Table.Tr>
            ))}
            {servers.length === 0 && (
              <Table.Tr>
                <Table.Td colSpan={5}>
                  <Text size="xs" c="dimmed">
                    {prompt.searching
                      ? 'No server has answered yet. The search keeps running.'
                      : 'No server answered.'}
                  </Text>
                </Table.Td>
              </Table.Tr>
            )}
          </Table.Tbody>
        </Table>

        <div className="launcher-server-cards">
          {servers.map((server, index) => (
            <div className="launcher-server-card" key={server.id || server.ip}>
              <div className="launcher-server-card-top">
                <Text size="xs" c="dimmed">
                  {index + 1}
                </Text>
                <Text size="xs" className="launcher-server-ip">
                  {server.latencyMs} ms
                </Text>
                <Text size="xs" c={server.version ? undefined : 'dimmed'}>
                  {server.version || 'unknown'}
                </Text>
                <Button
                  size="compact-sm"
                  variant="light"
                  className="launcher-server-card-use"
                  onClick={() => submit({ key: server.id || server.ip } as Answer, false, server.ip)}
                >
                  Use
                </Button>
              </div>
              <ServerAddresses server={server} />
            </div>
          ))}
          {servers.length === 0 && (
            <Text size="xs" c="dimmed">
              {prompt.searching
                ? 'No server has answered yet. The search keeps running.'
                : 'No server answered.'}
            </Text>
          )}
        </div>

        </div>

        <div className="launcher-question-actions">
          <Group gap="sm" align="flex-start">
            {actions
              .filter((action) => action.id !== 'host')
              .map((action) => (
                <Button
                  key={action.id}
                  size="compact-sm"
                  variant="light"
                  onClick={() => submit({ action: action.id } as Answer)}
                >
                  {action.label}
                </Button>
              ))}
            {prompt.needsHost && hostAction && (
              <div className="launcher-host">
                <Group
                  gap={0}
                  align="flex-start"
                  wrap="nowrap"
                  className={
                    refusal?.host
                      ? 'launcher-host-form launcher-host-form--error'
                      : 'launcher-host-form'
                  }
                >
                  <TextInput
                    size="xs"
                    className="launcher-host-input"
                    aria-label="Server host"
                    aria-invalid={refusal?.host ? true : undefined}
                    aria-describedby={refusal?.host ? hostErrorId : undefined}
                    placeholder="server.local or 192.168.1.10"
                    value={host}
                    onChange={(event) => {
                      setHost(event.currentTarget.value)
                      if (refusal) setRefusal(null)
                    }}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter') submitHost()
                    }}
                  />
                  <Button
                    size="compact-sm"
                    variant="light"
                    className="launcher-host-connect"
                    onClick={submitHost}
                  >
                    Connect
                  </Button>
                </Group>
                {refusal?.host && (
                  <Text size="xs" c="red" id={hostErrorId} role="alert">
                    {refusal.text}
                  </Text>
                )}
              </div>
            )}
          </Group>

          {refusal && !refusal.host && (
            <Text size="xs" c="red">
              {refusal.text}
            </Text>
          )}
        </div>
      </Stack>
    )
  }

  if (prompt.kind === 'confirmStartServer') {
    return (
      <Stack gap="xs">
        <Title order={5} size="sm">
          {prompt.text}
        </Title>
        <Group gap="sm">
          <Button variant="filled" onClick={() => submit({ accept: true } as Answer)}>
            Start it
          </Button>
          <Button variant="subtle" onClick={() => submit({ accept: false } as Answer)}>
            Cancel
          </Button>
        </Group>
        {refusal && (
          <Text size="xs" c="red">
            {refusal.text}
          </Text>
        )}
      </Stack>
    )
  }

  return (
    <Stack gap="xs">
      <Title order={5} size="sm">
        {prompt.text}
      </Title>
    </Stack>
  )
}

/** The kinds a picker answers: a path the run could not use. The two server
 * answers are buttons of their own, because what they change is a decision and
 * not a value to point at. */
function isPathKind(kind: MissingKind): boolean {
  return (
    kind === MissingKind.MissingClientExecutable ||
    kind === MissingKind.MissingClientPath ||
    kind === MissingKind.MissingIsolationPath
  )
}

/** The reverts a failure leaves worth offering, and the words for them. */
function revertableKinds(outcome: StartOutcome, reverting?: boolean): RevertKind[] {
  if (reverting) return []
  return (outcome.recovery ?? []) as RevertKind[]
}

function revertLabel(kind: RevertKind): string {
  switch (kind) {
    case RevertKind.RevertHosts:
      return 'Remove the hosts entry'
    case RevertKind.RevertCertificates:
      return 'Remove the certificate'
    case RevertKind.RevertMetadata:
      return 'Restore the metadata'
    case RevertKind.RevertProfiles:
      return 'Restore the profiles'
    default:
      return 'Put the machine back'
  }
}
