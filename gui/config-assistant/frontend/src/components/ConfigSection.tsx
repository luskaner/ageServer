import type { ReactNode } from "react";
import { Box, Card, Group, Stack, Text } from "@mantine/core";
import { SectionHeading } from "@ageserver/ui";

type Props = {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
};

/**
 * A page section whose heading and subtitle sit above the card, as in the
 * WinUI settings pages and the other configurators. The card holds only the
 * controls, never the section title.
 */
export default function ConfigSection({ title, description, action, children }: Props) {
  return (
    <Stack gap="sm">
      <Group justify="space-between" align="flex-end" gap="md" wrap="nowrap">
        <Box style={{ minWidth: 0 }}>
          <SectionHeading level="section">{title}</SectionHeading>
          {description ? (
            <Text size="xs" c="dimmed" mt={2}>
              {description}
            </Text>
          ) : null}
        </Box>
        {action}
      </Group>
      <Card withBorder className="app-card">
        {children}
      </Card>
    </Stack>
  );
}
