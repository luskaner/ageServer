import React from 'react';
import { Modal, ScrollArea, Stack, Text } from '@mantine/core';

export interface ModalShellProps {
    opened: boolean;
    title: string;
    /** The question or the warning, above whatever the dialog asks for. */
    message?: string;
    /** Height the question area may grow to before it scrolls. */
    maxBodyHeight?: number;
    /**
     * What Escape answers. A dialog that leaves it out takes no escape at all —
     * a question a run is waiting on is not dismissed by accident — and one that
     * passes it is dismissed only by the answer it names, usually Cancel.
     */
    onEscape?: () => void;
    children?: React.ReactNode;
}

/**
 * A blocking question in the surface Windows 11 gives its dialogs: an opaque
 * panel over a translucent overlay, because the document body is transparent so
 * the native backdrop shows through. Every prompt of the launcher uses it, so a
 * dialog always looks the same whether it lists servers or asks to continue.
 */
export const ModalShell: React.FC<ModalShellProps> = ({
    opened,
    title,
    message,
    maxBodyHeight = 320,
    onEscape,
    children,
}) => (
    <Modal
        opened={opened}
        onClose={() => onEscape?.()}
        title={title}
        centered
        withCloseButton={false}
        closeOnClickOutside={false}
        closeOnEscape={onEscape !== undefined}
        classNames={{
            content: 'app-modal-content',
            header: 'app-modal-header',
            title: 'app-modal-title',
        }}
    >
        <Stack gap="md">
            {message && <Text size="sm">{message}</Text>}
            {children && (
                <ScrollArea.Autosize mah={maxBodyHeight} type="auto">
                    {children}
                </ScrollArea.Autosize>
            )}
        </Stack>
    </Modal>
);
