import React from 'react';
import { ActionIcon, Button, Group, Input, Stack, Text } from '@mantine/core';
import { IconPlus, IconTrash, IconWorld } from '@tabler/icons-react';
import { SettingCard } from '@ageserver/ui';
import { ValidationErrors } from '../types';

export type ProxyServiceKey = 'Main' | 'Api' | 'Cdn';

interface OmittedHeadersCardProps {
    service: ProxyServiceKey;
    title: string;
    description: string;
    headers: string[];
    errors: ValidationErrors;
    expanded: boolean;
    disabled?: boolean;
    onToggle: () => void;
    onChange: (headers: string[]) => void;
    onCommit: () => void;
}

/**
 * The request headers removed from the requests sent to one official service.
 * The card stays a single SettingCard row, like every other setting.
 */
export const OmittedHeadersCard: React.FC<OmittedHeadersCardProps> = ({
    service,
    title,
    description,
    headers,
    errors,
    expanded,
    disabled,
    onToggle,
    onChange,
    onCommit,
}) => {
    const field = `Proxy.${service}.OmitHeaders`;
    const count = headers.length;
    const value = count === 0 ? 'None' : `${count} ${count === 1 ? 'header' : 'headers'}`;
    return (
        <SettingCard
            icon={<IconWorld size={20} stroke={1.6} />}
            title={title}
            description={description}
            value={value}
            error={errors[field]}
            disabled={disabled}
            expanded={expanded}
            onToggle={onToggle}
            details={
                <div style={{ width: '100%', maxWidth: 560 }}>
                    <Stack gap="xs" style={{ width: '100%' }}>
                        {headers.length === 0 && (
                            <Text size="sm" c="dimmed">
                                No header is omitted.
                            </Text>
                        )}
                        {headers.map((header, index) => (
                            <Stack key={index} gap={4}>
                                <Group gap="xs" wrap="nowrap" justify="space-between">
                                    <Input
                                        value={header}
                                        onChange={(event) => {
                                            const next = [...headers];
                                            next[index] = event.target.value;
                                            onChange(next);
                                        }}
                                        onBlur={onCommit}
                                        placeholder="Header name (for example User-Agent)"
                                        aria-label={`${title} omitted header ${index + 1}`}
                                        style={{ flex: 1 }}
                                        disabled={disabled}
                                    />
                                    <ActionIcon
                                        variant="subtle"
                                        color="gray"
                                        size="sm"
                                        aria-label={`Remove ${title} omitted header ${index + 1}`}
                                        disabled={disabled}
                                        onClick={() => {
                                            const next = [...headers];
                                            next.splice(index, 1);
                                            onChange(next);
                                            onCommit();
                                        }}
                                    >
                                        <IconTrash size={16} stroke={1.6} />
                                    </ActionIcon>
                                </Group>
                                {errors[`${field}.${index}`] && (
                                    <Input.Error>{errors[`${field}.${index}`]}</Input.Error>
                                )}
                            </Stack>
                        ))}
                        <Button
                            variant="default"
                            size="compact-sm"
                            w="fit-content"
                            leftSection={<IconPlus size={15} stroke={1.8} />}
                            disabled={disabled || headers.some((header) => header.trim() === '')}
                            onClick={() => onChange([...headers, ''])}
                        >
                            Add header
                        </Button>
                    </Stack>
                </div>
            }
        />
    );
};
