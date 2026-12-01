import React from 'react'
import { Group, SimpleGrid, Stack, Text, UnstyledButton } from '@mantine/core'
import { IconChevronRight } from '@tabler/icons-react'
import { InfoBar } from '@ageserver/ui'
import { GameView } from '../../bindings/github.com/luskaner/ageServer/gui/launcher'
import { presentationOf } from '../games'

interface GamePickerProps {
  games: GameView[]
  onSelect: (game: GameView) => void
}

/**
 * Step 1: one card per supported title. The card carries the title and the
 * edition it is; the identifier the configuration uses and its files stay off
 * the card, because a person choosing a game is not choosing a file.
 */
export const GamePicker: React.FC<GamePickerProps> = ({ games, onSelect }) => {
  const noneConfigured = games.every((game) => !game.mainConfigPath)
  return (
    <Stack gap="md">
      {noneConfigured && (
        <InfoBar severity="info">
          No config.toml was found next to the launcher. The defaults will be used.
        </InfoBar>
      )}

      <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="sm">
        {games.map((game) => {
          const presentation = presentationOf(game.id)
          return (
            <UnstyledButton
              key={game.id}
              className="launcher-game"
              onClick={() => onSelect(game)}
              aria-label={`Launch ${presentation.title}`}
            >
              <Group wrap="nowrap" gap="md">
                <span className="launcher-game-icon" aria-hidden="true">
                  <span className="launcher-game-mark">{presentation.mark}</span>
                </span>
                <Stack gap={2} style={{ flex: 1, minWidth: 0 }}>
                  <Text size="sm" fw={600} truncate>
                    {presentation.title}
                  </Text>
                  <Text size="xs" c="dimmed" truncate>
                    {presentation.edition}
                  </Text>
                </Stack>
                <IconChevronRight size={16} stroke={1.8} className="launcher-game-chevron" />
              </Group>
            </UnstyledButton>
          )
        })}
      </SimpleGrid>
    </Stack>
  )
}
