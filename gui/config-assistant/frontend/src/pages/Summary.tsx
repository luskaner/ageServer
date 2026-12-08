import { useState } from "react";
import { Badge, Button, Card, Group, List, Stack, Text } from "@mantine/core";
import { IconCircleCheck, IconFileText, IconSettings } from "@tabler/icons-react";
import { InfoBar, SectionHeading, SettingCard, WinUICheckbox } from "@ageserver/ui";
import { backend, describeError, type State } from "../api";
import type { Commit } from "../types";

type Props = {
  state: State;
  commit: Commit;
};

export default function Summary({ state, commit }: Props) {
  const summary = state.summary;
  const [editorError, setEditorError] = useState<string | null>(null);
  const [showDetails, setShowDetails] = useState(false);

  const openEditor = (action: () => Promise<void>) => {
    setEditorError(null);
    void action().catch((failure) => setEditorError(describeError(failure)));
  };

  const editors = state.editors;
  // The server and manager editors are only relevant when the chosen options
  // use them: a launch that connects to a server has nothing local to edit,
  // and the manager picture only exists when that step is enabled.
  const showServer =
    Boolean(editors.server) && state.general.loaded && state.general.config.start !== "false";
  const managerUsed =
    state.battleServer.enabled ||
    (state.general.loaded && state.general.config.managerRun !== "false");
  const showManager = Boolean(editors.manager) && managerUsed;
  const primaryEditor = editors.launcher
    ? () => backend.OpenLauncherEditor()
    : showServer
      ? () => backend.OpenServerEditor()
      : showManager
        ? () => backend.OpenBattleServerEditor()
        : null;
  const foundEditor = Boolean(primaryEditor);

  if (!summary.applied) {
    return (
      <Stack gap="md" maw={760}>
        <InfoBar severity="info">
          <Text size="sm">
            Nothing has been applied yet. Go back to the previous step and press “Apply”.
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
      {validation.length > 0 ? (
        <InfoBar
          severity={validation.some((issue) => issue.severity === "error") ? "error" : "warning"}
        >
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
        </InfoBar>
      ) : null}

      {summary.warnings && summary.warnings.length > 0 ? (
        <InfoBar severity="warning">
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
        </InfoBar>
      ) : null}

      {editorError ? (
        <InfoBar severity="error">
          <Text size="sm">{editorError}</Text>
        </InfoBar>
      ) : null}

      <div className="done-banner">
        <span className="done-banner-icon" aria-hidden="true">
          <IconCircleCheck size={22} stroke={1.8} />
        </span>
        <div style={{ minWidth: 0 }}>
          <Text size="sm" fw={600}>
            Configuration applied successfully.
          </Text>
          <Text size="xs" c="dimmed">
            Existing files were copied to a timestamped .bak first.
          </Text>
        </div>
      </div>

      <Card withBorder className="app-card">
        <WinUICheckbox
          label="Start the launcher after finishing"
          checked={state.startLauncher}
          onChange={(checked) => void commit(() => backend.SetStartLauncher(checked))}
        />
        <Text size="xs" c="dimmed" mt={6}>
          Finish closes this assistant and opens the ageServer launcher.
        </Text>
      </Card>

      <SettingCard
        title="Change something later"
        description="Edit the launcher's configuration in the configuration editor, or rerun this assistant."
        control={
          <Button
            variant="default"
            leftSection={<IconSettings size={16} />}
            disabled={!foundEditor}
            onClick={primaryEditor ? () => openEditor(primaryEditor) : undefined}
          >
            Open config editor
          </Button>
        }
      />

      {!foundEditor ? (
        <Text size="xs" c="dimmed">
          No configuration editor was found. They ship in the full archive next to the launcher,
          server and battle-server-manager.
        </Text>
      ) : null}

      <SettingCard
        title="Something went wrong?"
        description="The log lists every download verification and write."
        control={
          <Button
            variant="default"
            leftSection={<IconFileText size={16} />}
            onClick={() => void backend.OpenLog().catch(() => undefined)}
          >
            Open log
          </Button>
        }
      />

      <SettingCard
        title="What was written"
        description="The choices, the files and the backups this run produced."
        expanded={showDetails}
        onToggle={() => setShowDetails((open) => !open)}
        details={
          <Stack gap="md">
            {(summary.decisions ?? []).length > 0 ? (
              <Stack gap={6}>
                <SectionHeading level="section">How it was configured</SectionHeading>
                {(summary.decisions ?? []).map((decision) => (
                  <Group key={decision.label} justify="space-between" align="flex-start" gap="sm">
                    <Stack gap={0} style={{ minWidth: 0 }}>
                      <Text size="xs" c="dimmed">
                        {decision.label}
                      </Text>
                      <Text size="sm" className="path-preview">
                        {decision.value}
                      </Text>
                    </Stack>
                    <Badge
                      size="xs"
                      variant="light"
                      color={
                        decision.source === "automatic"
                          ? "blue"
                          : decision.source === "user"
                            ? "teal"
                            : "gray"
                      }
                    >
                      {decision.source === "automatic"
                        ? "Automatic"
                        : decision.source === "user"
                          ? "You chose"
                          : "Default"}
                    </Badge>
                  </Group>
                ))}
              </Stack>
            ) : null}

            {state.useEmu ? (
              <Stack gap={4}>
                <SectionHeading level="section">Emulator</SectionHeading>
                <Text size="xs" c="dimmed" className="path-preview">
                  {emu.emuDir}
                </Text>
                <List size="sm" spacing={2} icon={<IconFileText size={14} />}>
                  {(emu.files ?? []).map((file) => (
                    <List.Item key={file}>
                      <span className="path-preview">{file}</span>
                    </List.Item>
                  ))}
                </List>
                {emu.dlls && emu.dlls.length > 0 ? (
                  <Text size="xs" c="dimmed">
                    DLLs: {emu.dlls.join(", ")}
                  </Text>
                ) : null}
                {emu.backups && emu.backups.length > 0 ? (
                  <Stack gap={2} mt="xs">
                    <Text size="xs" fw={600}>
                      Backups
                    </Text>
                    {emu.backups.map((backup) => (
                      <Text key={backup} size="xs" c="dimmed" className="path-preview">
                        {backup}
                      </Text>
                    ))}
                  </Stack>
                ) : null}
              </Stack>
            ) : null}

            <Stack gap={4}>
              <SectionHeading level="section">Launcher</SectionHeading>
              {launcher.path ? (
                <>
                  <Text size="xs" className="path-preview">
                    {launcher.path}
                  </Text>
                  <Text size="xs" c="dimmed" className="path-wrap">
                    {launcher.created ? "Created from the template." : "Edited in place."}
                    {launcher.backup ? ` Backup: ${launcher.backup}` : ""}
                  </Text>
                  {launcher.args && launcher.args.length > 0 ? (
                    <Text size="xs" c="dimmed" className="path-preview">
                      {launcher.args.join(" ")}
                    </Text>
                  ) : null}
                </>
              ) : (
                <Text size="xs" c="dimmed">
                  The launcher was not configured.
                </Text>
              )}
              {summary.general && (summary.general.mainPath || summary.general.gamePath) ? (
                <>
                  <Text size="xs" className="path-preview">
                    {summary.general.mainPath}
                  </Text>
                  <Text size="xs" c="dimmed">
                    {summary.general.createdMain ? "Created from the template." : "Edited in place."}
                  </Text>
                  {summary.general.gamePath ? (
                    <>
                      <Text size="xs" className="path-preview">
                        {summary.general.gamePath}
                      </Text>
                      <Text size="xs" c="dimmed">
                        {summary.general.createdGame ? "Created from the template." : "Edited in place."}
                      </Text>
                    </>
                  ) : null}
                </>
              ) : null}
            </Stack>

            {summary.battleServer && summary.battleServer.path ? (
              <Stack gap={4}>
                <SectionHeading level="section">Battle server manager</SectionHeading>
                <Text size="xs" className="path-preview">
                  {summary.battleServer.path}
                </Text>
                <Text size="xs" c="dimmed" className="path-wrap">
                  {summary.battleServer.created ? "Created from the template." : "Edited in place."}
                  {summary.battleServer.backup ? ` Backup: ${summary.battleServer.backup}` : ""}
                </Text>
              </Stack>
            ) : null}

            {showServer || showManager ? (
              <Group gap="sm">
                {showServer ? (
                  <Button
                    variant="subtle"
                    size="compact-sm"
                    leftSection={<IconSettings size={16} />}
                    onClick={() => openEditor(() => backend.OpenServerEditor())}
                  >
                    Open the server editor
                  </Button>
                ) : null}
                {showManager ? (
                  <Button
                    variant="subtle"
                    size="compact-sm"
                    leftSection={<IconSettings size={16} />}
                    onClick={() => openEditor(() => backend.OpenBattleServerEditor())}
                  >
                    Open the battle server editor
                  </Button>
                ) : null}
              </Group>
            ) : null}

            <Text size="xs" c="dimmed" className="path-preview">
              {summary.logPath}
            </Text>
          </Stack>
        }
      />
    </Stack>
  );
}
