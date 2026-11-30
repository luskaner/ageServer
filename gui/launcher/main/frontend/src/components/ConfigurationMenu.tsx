import React, { useState } from 'react'
import { ActionIcon, Button, Group, Menu, Modal, Stack, Text } from '@mantine/core'
import { IconAdjustmentsHorizontal, IconDeviceGamepad2, IconSettings } from '@tabler/icons-react'
import { GameView, SystemService } from '../../bindings/github.com/luskaner/ageServer/gui/launcher'
import { presentationOf } from '../games'

const DIALOG_CLASS_NAMES = {
  content: 'app-modal-content',
  header: 'app-modal-header',
  title: 'app-modal-title',
}
const DIALOG_OVERLAY_PROPS = { backgroundOpacity: 0.6, blur: 2 }

interface ConfigurationMenuProps {
  games: GameView[]
  /** The game whose session is open; absent on the picker, where every game is offered. */
  game?: GameView | null
}

function failureText(failure: unknown): string {
  if (failure instanceof Error) return failure.message
  return String(failure)
}

/**
 * The way into the separate configurator from the launcher window: its global
 * document, and the selected game's document once a game has been chosen. On
 * the picker the game submenu is the catalog's own list.
 */
export const ConfigurationMenu: React.FC<ConfigurationMenuProps> = ({ games, game }) => {
  const [error, setError] = useState<string | null>(null)
  // The configuration file the launcher resolved; the editor has to open that
  // one, not whichever file it would find by itself.
  const mainPath =
    game?.mainConfigPath || games.find((entry) => entry.mainConfigPath)?.mainConfigPath || ''
  const gameEntries = game ? [game] : games

  const open = async (configPath: string, gameID: string) => {
    try {
      await SystemService.OpenConfiguration(configPath, gameID, '')
    } catch (failure) {
      setError(failureText(failure))
    }
  }

  return (
    <>
      <Menu position="bottom-end" width={280} withinPortal shadow="md">
        <Menu.Target>
          <ActionIcon
            variant="subtle"
            size="lg"
            aria-label="Configuration"
            title="Configuration"
          >
            <IconSettings size={19} stroke={1.7} />
          </ActionIcon>
        </Menu.Target>
        <Menu.Dropdown>
          <Menu.Label>Launcher configuration</Menu.Label>
          <Menu.Item
            leftSection={<IconAdjustmentsHorizontal size={16} stroke={1.7} />}
            onClick={() => void open(mainPath, '')}
          >
            Global configuration
          </Menu.Item>
          {gameEntries.length > 0 && (
            <>
              <Menu.Divider />
              <Menu.Label>{game ? 'Game configuration' : 'Game configurations'}</Menu.Label>
              {gameEntries.map((entry) => (
                <Menu.Item
                  key={entry.id}
                  leftSection={<IconDeviceGamepad2 size={16} stroke={1.7} />}
                  onClick={() => void open(entry.mainConfigPath || mainPath, entry.id)}
                >
                  {presentationOf(entry.id).title}
                </Menu.Item>
              ))}
            </>
          )}
        </Menu.Dropdown>
      </Menu>

      <Modal
        opened={error !== null}
        onClose={() => setError(null)}
        title="Configuration could not be opened"
        centered
        size="md"
        classNames={DIALOG_CLASS_NAMES}
        overlayProps={DIALOG_OVERLAY_PROPS}
      >
        <Stack gap="md">
          <Text size="sm">{error}</Text>
          <Group justify="flex-end">
            <Button variant="light" onClick={() => setError(null)}>
              Close
            </Button>
          </Group>
        </Stack>
      </Modal>
    </>
  )
}
