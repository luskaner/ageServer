import { Badge, Button, Card, Group, List, Stack, Text } from "@mantine/core";
import { IconAlertTriangle, IconCheck, IconFileText, IconFolderOpen } from "@tabler/icons-react";
import { InfoBar, SectionHeading } from "@ageserver/ui";
import { backend, type State } from "../api";

type Props = {
  state: State;
};

export default function Summary({ state }: Props) {
  const summary = state.summary;

  if (!summary.applied) {
    return (
      <Stack gap="md" maw={760}>
        <InfoBar severity="info">
          <Text size="sm">
            Nothing has been applied yet. Go back to the previous step and press “Apply
            configuration”.
          </Text>
        </InfoBar>
      </Stack>
    );
  }

  const emu = summary.emu;
  const launcher = summary.launcher;
  const validation = summary.validation ?? [];

  return (
    <Stack gap="md" maw={900}>
      <Group gap="sm">
        <IconCheck size={26} color="var(--mantine-color-teal-4)" />
        <Text size="lg" fw={650}>
          Configuration written
        </Text>
      </Group>

      <Card withBorder className="app-card">
        <Group justify="space-between" mb="xs">
          <SectionHeading level="section">Emulator</SectionHeading>
          <Badge variant="light">{emu.emuDir}</Badge>
        </Group>
        <List size="sm" spacing={3} icon={<IconFileText size={14} />}>
          {(emu.files ?? []).map((file) => (
            <List.Item key={file}>
              <span className="path-preview">{file}</span>
            </List.Item>
          ))}
        </List>
        {emu.dlls && emu.dlls.length > 0 ? (
          <Text size="xs" c="dimmed" mt="xs">
            DLLs: {emu.dlls.join(", ")}
          </Text>
        ) : null}
      </Card>

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          Launcher
        </SectionHeading>
        {launcher.path ? (
          <Stack gap={4} mt="xs">
            <Text size="sm" className="path-preview">
              {launcher.path}
            </Text>
            <Text size="xs" c="dimmed">
              {launcher.created ? "Created from the template." : "Edited in place."}
              {launcher.backup ? ` Backup: ${launcher.backup}` : ""}
            </Text>
            {launcher.args && launcher.args.length > 0 ? (
              <Text size="xs" c="dimmed" className="path-preview">
                {launcher.args.join(" ")}
              </Text>
            ) : null}
          </Stack>
        ) : (
          <Text size="xs" c="dimmed" mt="xs">
            The launcher was not configured.
          </Text>
        )}
      </Card>

      {validation.length > 0 ? (
        <InfoBar severity={validation.some((issue) => issue.severity === "error") ? "error" : "warning"}>
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Stack gap={4}>
              <Text size="sm" fw={600}>
                Issues found in the launcher configuration
              </Text>
              {validation.map((issue, index) => (
                <Text size="sm" key={index}>
                  <strong>{issue.field}</strong>: {issue.message}
                </Text>
              ))}
              <Text size="xs" c="dimmed">
                The configuration was still written; fix the launcher's file and apply again to
                recheck.
              </Text>
            </Stack>
          </Group>
        </InfoBar>
      ) : (
        <InfoBar severity="info">
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconCheck size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Text size="sm">The launcher's configuration passed the validation.</Text>
          </Group>
        </InfoBar>
      )}

      {summary.warnings && summary.warnings.length > 0 ? (
        <InfoBar severity="warning">
          <Group gap={6} wrap="nowrap" align="flex-start">
            <IconAlertTriangle size={16} style={{ flexShrink: 0, marginTop: 2 }} />
            <Stack gap={4}>
              <Text size="sm" fw={600}>
                Notes
              </Text>
              {summary.warnings.map((warning, index) => (
                <Text size="sm" key={index}>
                  {warning}
                </Text>
              ))}
            </Stack>
          </Group>
        </InfoBar>
      ) : null}

      {emu.backups && emu.backups.length > 0 ? (
        <Card withBorder className="app-card">
          <SectionHeading level="section" spaced>
            Backups
          </SectionHeading>
          <List size="sm" spacing={3} mt="xs">
            {emu.backups.map((backup) => (
              <List.Item key={backup}>
                <span className="path-preview">{backup}</span>
              </List.Item>
            ))}
          </List>
        </Card>
      ) : null}

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          What now
        </SectionHeading>
        <Text size="sm" mt="xs">
          Start the ageServer launcher, choose this game and host or join a match. The assistant has
          not started anything.
        </Text>
        <Group mt="md" gap="sm">
          <Button
            variant="light"
            leftSection={<IconFolderOpen size={16} />}
            onClick={() => void backend.OpenFolder(emu.emuDir).catch(() => undefined)}
          >
            Open the emulator folder
          </Button>
          {launcher.path ? (
            <Button
              variant="light"
              leftSection={<IconFolderOpen size={16} />}
              onClick={() => void backend.OpenFolder(state.launcher.root).catch(() => undefined)}
            >
              Open the launcher folder
            </Button>
          ) : null}
          <Button
            variant="subtle"
            leftSection={<IconFileText size={16} />}
            onClick={() => void backend.OpenLog().catch(() => undefined)}
          >
            Open the log
          </Button>
        </Group>
        <Text size="xs" c="dimmed" mt="sm" className="path-preview">
          {summary.logPath}
        </Text>
      </Card>

    </Stack>
  );
}
