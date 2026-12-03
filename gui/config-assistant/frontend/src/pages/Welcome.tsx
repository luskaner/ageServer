import { Button, Card, Group, List, Stack, Text } from "@mantine/core";
import { IconArrowRight, IconShieldCheck } from "@tabler/icons-react";
import { InfoBar, SectionHeading } from "@ageserver/ui";
import { backend, type State } from "../api";
import type { Run } from "../types";

type Props = {
  state: State;
  run: Run;
  next: () => void;
};

export default function Welcome({ state, run, next }: Props) {
  const steps = (state.steps ?? []).filter((step) => step.id !== "welcome");
  return (
    <Stack gap="md" maw={820}>
      <Group>
        <Button
          rightSection={<IconArrowRight size={18} />}
          onClick={async () => {
            const nextState = await run("Opening the assistant…", () => backend.Begin());
            if (nextState) {
              next();
            }
          }}
        >
          Start
        </Button>
        <Text size="xs" c="dimmed">
          {state.hostOs} host
        </Text>
      </Group>

      <InfoBar severity="error">
        <Text size="sm" fw={600} mb={4}>
          Legal notice
        </Text>
        ONLY FOLLOW THIS IF YOU HAVE A LEGAL LICENSE IN THE RESPECTIVE PLATFORM FOR THE GAME AND THE
        CONFIGURED DLCS. The assistant does not download any game: it configures the copy you already
        installed.
      </InfoBar>

      <Card withBorder className="app-card">
        <Group gap="xs" mb="sm">
          <IconShieldCheck size={18} />
          <SectionHeading level="section">What it will do</SectionHeading>
        </Group>
        <List size="sm" spacing={4}>
          {steps.map((step) => (
            <List.Item key={step.id}>
              <Text span fw={500}>
                {step.label}
              </Text>
              <Text span c="dimmed">
                {" — "}
                {step.hint}
              </Text>
            </List.Item>
          ))}
        </List>
      </Card>

      <InfoBar severity="info">
        <Text size="sm" fw={600} mb={4}>
          Antivirus and SmartScreen
        </Text>
        One or more binaries may be flagged by antivirus or SmartScreen. The README says they are
        false positives; the assistant verifies the release's OpenPGP signature and the SHA-256 of
        the archive before using anything it downloads.
      </InfoBar>

    </Stack>
  );
}
