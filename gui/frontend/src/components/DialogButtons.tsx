import React from 'react';
import { Button, Group } from '@mantine/core';

export interface DialogButtonsProps {
    /** Label of the button that goes ahead. */
    acceptLabel: string;
    /** Label of the button that declines; omitted when there is nothing to decline. */
    cancelLabel?: string;
    onAccept: () => void;
    onCancel?: () => void;
    /** Disables the accepting button, for a choice that cannot be made yet. */
    acceptDisabled?: boolean;
}

/**
 * The row every prompt of the launcher ends with. The declining action sits
 * first and is never filled, which is how Windows orders its dialogs: the
 * button that goes ahead is the one the eye lands on.
 */
export const DialogButtons: React.FC<DialogButtonsProps> = ({
    acceptLabel,
    cancelLabel,
    onAccept,
    onCancel,
    acceptDisabled = false,
}) => (
    <Group justify="flex-end" gap="sm">
        {cancelLabel && onCancel && (
            <Button variant="default" onClick={onCancel}>
                {cancelLabel}
            </Button>
        )}
        <Button onClick={onAccept} disabled={acceptDisabled}>
            {acceptLabel}
        </Button>
    </Group>
);
