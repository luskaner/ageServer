import React, { useEffect, useRef } from 'react';
import { Button, Group, TextInput } from '@mantine/core';
import { notifications } from '@mantine/notifications';
import { IconFolderOpen } from '@tabler/icons-react';

export interface PathPickerInputProps {
    value: string;
    onChange: (value: string) => void;
    /** Native picker to open; an empty answer keeps the current path. */
    picker: () => Promise<string>;
    disabled?: boolean;
    /** Called once a path was picked, so the new value can be validated. */
    onSelect?: () => void;
    /** Accessible name of the path field. */
    ariaLabel?: string;
    /** Text shown while no path was picked. */
    placeholder?: string;
    /** Title of the notification shown when the picker fails. */
    failureTitle?: string;
    /** Keeps the path read-only, so it can only be chosen in the native dialog. */
    readOnly?: boolean;
    /** Text of the browse button. */
    browseLabel?: string;
}

/**
 * Path shown next to the button that opens a platform picker. The custom files
 * folder and the mods paths are only chosen there; a custom launcher or server
 * path stays editable, because it may contain environment variables.
 */
export const PathPickerInput: React.FC<PathPickerInputProps> = ({
    value,
    onChange,
    picker,
    disabled = false,
    onSelect,
    ariaLabel = 'Path',
    placeholder = 'No path selected',
    failureTitle = 'Path not selected',
    readOnly = false,
    browseLabel = 'Browse…',
}) => {
    // The native picker is modal, so the button has no busy state to show: it
    // looks the same while the dialog is open. The flag only keeps a second
    // call from piling up when the dialog is closed before the binding
    // answers; it is not rendered, so a slow answer never leaves the button
    // looking like it is still loading.
    const picking = useRef(false);
    const pickGeneration = useRef(0);

    // The window gets the focus back as soon as the native picker closes, which
    // can be a little before the binding answers: releasing the flag here lets
    // the next pick start right away instead of waiting for that answer.
    useEffect(() => {
        const releasePicker = () => {
            picking.current = false;
        };
        window.addEventListener('focus', releasePicker);
        return () => window.removeEventListener('focus', releasePicker);
    }, []);

    const pick = async () => {
        if (picking.current) return;
        picking.current = true;
        const generation = ++pickGeneration.current;
        try {
            // Closing the picker answers with an empty path, which keeps the
            // path that is already set.
            const picked = await picker();
            if (!picked) return;
            onChange(picked);
            onSelect?.();
        } catch (error) {
            notifications.show({
                color: 'red',
                title: failureTitle,
                message: error instanceof Error ? error.message : String(error),
            });
        } finally {
            // A pick started after this one owns the flag now.
            if (generation === pickGeneration.current) picking.current = false;
        }
    };

    return (
        <Group gap={0} wrap="nowrap" align="center" w="100%">
            <TextInput
                value={value}
                readOnly={readOnly}
                onChange={(event) => onChange(event.currentTarget.value)}
                disabled={disabled}
                placeholder={placeholder}
                aria-label={ariaLabel}
                title={value || undefined}
                style={{ flex: 1, minWidth: 0 }}
                styles={{
                    input: {
                        cursor: readOnly ? 'default' : undefined,
                        borderTopRightRadius: 0,
                        borderBottomRightRadius: 0,
                    },
                }}
            />
            <Button
                variant="default"
                leftSection={<IconFolderOpen size={16} stroke={1.6} />}
                onClick={pick}
                disabled={disabled}
                styles={{
                    root: {
                        flexShrink: 0,
                        borderTopLeftRadius: 0,
                        borderBottomLeftRadius: 0,
                        borderLeftWidth: 0,
                    },
                }}
            >
                {browseLabel}
            </Button>
        </Group>
    );
};
