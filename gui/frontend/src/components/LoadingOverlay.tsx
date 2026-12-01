import React from 'react';
import { Box, Loader, Stack, Text } from '@mantine/core';

export interface LoadingOverlayProps {
    /** Whether the overlay covers the window. */
    opened: boolean;
    /** What is happening, shown under the spinner. */
    label?: string;
}

/**
 * Full-window busy surface used while a document is read from disk or written
 * back: it blocks every click and paints the wait over the editor, so a slow
 * load cannot be mistaken for a frozen window. It is fixed, so it covers the
 * header and the navigation rail too.
 */
export const LoadingOverlay: React.FC<LoadingOverlayProps> = ({ opened, label = 'Loading…' }) => {
    if (!opened) return null;
    return (
        <Box
            role="status"
            aria-live="polite"
            aria-busy="true"
            style={{
                position: 'fixed',
                inset: 0,
                // Above the AppShell header and rail, below a dialog: the
                // overwrite question has to stay clickable while a save is
                // still waiting for its answer.
                zIndex: 150,
                display: 'grid',
                placeItems: 'center',
                background: 'color-mix(in srgb, var(--mantine-color-default) 72%, transparent)',
                backdropFilter: 'blur(4px)',
            }}
        >
            <Stack align="center" gap="sm">
                <Loader size="md" />
                <Text size="sm" c="dimmed">
                    {label}
                </Text>
            </Stack>
        </Box>
    );
};
