import React from 'react';
import { Button, Code, Modal, Stack, Text } from '@mantine/core';
import { IconDeviceGamepad2 } from '@tabler/icons-react';
import { AVAILABLE_GAMES } from '../types';

interface GameDocumentDialogProps {
    opened: boolean;
    path: string;
    onSelect: (gameId: string) => void;
    onClose: () => void;
}

/**
 * A per-game configuration can be renamed, so its game cannot always be read
 * from the file name. The user chooses it here and the file keeps its name.
 */
export const GameDocumentDialog: React.FC<GameDocumentDialogProps> = ({ opened, path, onSelect, onClose }) => {
    const fileName = path.split(/[\\/]/).pop() || path;
    return (
        <Modal
            opened={opened}
            onClose={onClose}
            title="Choose the game for this configuration"
            centered
            size="sm"
            radius="lg"
            overlayProps={{ backgroundOpacity: 0.45, blur: 3 }}
            classNames={{
                content: 'app-modal-content',
                header: 'app-modal-header',
                title: 'app-modal-title',
            }}
        >
            <Stack gap="md">
                <Text size="sm">
                    The file name <Code>{fileName}</Code> does not identify a game. Choose the game this
                    configuration belongs to; the file will keep its current name and path.
                </Text>
                <Stack gap={4}>
                    {AVAILABLE_GAMES.map((game) => (
                        <Button
                            key={game.id}
                            size="sm"
                            variant="default"
                            fullWidth
                            justify="flex-start"
                            leftSection={<IconDeviceGamepad2 size={16} />}
                            onClick={() => onSelect(game.id)}
                        >
                            {game.name}
                        </Button>
                    ))}
                </Stack>
            </Stack>
        </Modal>
    );
};
