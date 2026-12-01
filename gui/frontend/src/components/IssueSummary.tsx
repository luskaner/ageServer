import React from 'react';
import { Stack, Text, UnstyledButton } from '@mantine/core';
import { InfoBar } from './InfoBar';

export interface IssueSummaryItem {
    field: string;
    message: string;
}

export interface IssueSummaryProps {
    tone: 'error' | 'warning';
    issues: IssueSummaryItem[];
    /** Readable name of the setting an issue points at. */
    labelFor: (field: string) => string;
    /** Opens the section that holds the setting and highlights its row. */
    onSelect: (field: string) => void;
}

/**
 * The validation result above a page, in the one shape both configurators use:
 * the count and what it means, then every issue with the setting it belongs to,
 * its message and a shortcut to the row. A count is never shown alone: a
 * warning nobody can find reads as noise.
 */
export const IssueSummary: React.FC<IssueSummaryProps> = ({ tone, issues, labelFor, onSelect }) => (
    <InfoBar severity={tone}>
        <Text size="sm" fw={600} mb={issues.length > 1 ? 6 : 2}>
            {issues.length} {tone === 'error' ? `error${issues.length === 1 ? '' : 's'}` : `warning${issues.length === 1 ? '' : 's'}`}
            {tone === 'error' ? ' block saving.' : '; they do not block saving.'}
        </Text>
        <Stack gap={2}>
            {issues.map((issue) => (
                <UnstyledButton
                    key={`${issue.field}:${issue.message}`}
                    onClick={() => onSelect(issue.field)}
                    title={issue.field}
                    style={{ textAlign: 'left', width: '100%', cursor: 'pointer' }}
                >
                    <Text size="sm">
                        <Text span fw={600}>
                            {labelFor(issue.field)}
                        </Text>
                        : {issue.message}{' '}
                        <Text span c="dimmed" aria-hidden="true">
                            →
                        </Text>
                    </Text>
                </UnstyledButton>
            ))}
        </Stack>
    </InfoBar>
);
