import { useEffect, useState } from "react";
import { Card, Select, Stack, Text, TextInput } from "@mantine/core";
import { InfoBar, SectionHeading } from "@ageserver/ui";
import type { Values } from "../../bindings/github.com/luskaner/ageServerLauncherCompanion/config-assistant/usercfg/models";
import { backend, type State } from "../api";
import type { Commit } from "../types";

type Props = {
  state: State;
  commit: Commit;
};

const fieldLabels: Record<string, string> = {
  accountName: "Account name",
  accountSteamId: "Steam ID",
  language: "Language",
  ipCountry: "Country",
};

export default function User({ state, commit }: Props) {
  const [values, setValues] = useState<Values>(state.user);

  useEffect(() => setValues(state.user), [state.user]);

  const languages = (state.languages ?? []).map((language) => ({
    value: language,
    label: language,
  }));
  const countries = (state.countries ?? []).map((country) => ({
    value: country.code,
    label: `${country.code} — ${country.name}`,
  }));

  const update = (next: Values, immediate = false) => {
    setValues(next);
    if (immediate) {
      void commit(() => backend.SetUser(next));
    }
  };

  return (
    <Stack gap="md" maw={760}>
      {(state.userIssues ?? []).length > 0 ? (
        <InfoBar severity="warning">
          <Text size="sm" fw={600} mb={4}>
            Check these fields
          </Text>
          <Stack gap={4}>
            {(state.userIssues ?? []).map((issue, index) => (
              <Text size="sm" key={index}>
                {fieldLabels[issue.field] ?? issue.field}: {issue.message}
              </Text>
            ))}
          </Stack>
        </InfoBar>
      ) : null}

      <Card withBorder className="app-card">
        <SectionHeading level="section" spaced>
          Account values
        </SectionHeading>
        <Stack gap="md" mt="xs">
          <TextInput
            label="Account name"
            description="Shown by the game and used for the profile folder."
            placeholder="Player"
            value={values.accountName}
            onChange={(event) => update({ ...values, accountName: event.currentTarget.value })}
            onBlur={() => void commit(() => backend.SetUser(values))}
          />
          <TextInput
            label="Steam ID"
            description="The 17-digit SteamID64. Leave empty to keep the emulator's default."
            placeholder="76561198000000000"
            value={values.accountSteamId}
            onChange={(event) => update({ ...values, accountSteamId: event.currentTarget.value })}
            onBlur={() => void commit(() => backend.SetUser(values))}
          />
          <Select
            label="Language"
            description="The game's language."
            placeholder="Automatic (english)"
            searchable
            clearable
            data={languages}
            value={values.language || null}
            onChange={(value) => update({ ...values, language: value ?? "" }, true)}
          />
          <Select
            label="Country"
            description="The ISO country the game reports, from the README's table."
            placeholder="Automatic (US)"
            searchable
            clearable
            data={countries}
            value={values.ipCountry || null}
            onChange={(value) => update({ ...values, ipCountry: value ?? "" }, true)}
          />
        </Stack>
      </Card>

      <Text size="xs" c="dimmed">
        These values are written to the launcher's user configuration on apply; they do not install
        or start anything.
      </Text>
    </Stack>
  );
}
