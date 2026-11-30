import React from 'react';
import { Progress, Stack, Text } from '@mantine/core';
import { IconLoader2 } from '@tabler/icons-react';

export interface ProgressLineProps {
    /** Last line of the run that is still in progress, if there is one. */
    label?: string;
    /** 0-100 while something measurable runs; omit for an indeterminate line. */
    percent?: number;
}

/**
 * The one thing a window can show while something is under way: the label the
 * presenter was given and, when there is a measurable fraction, the bar. It
 * stands in for the console's spinner.
 */
export const ProgressLine: React.FC<ProgressLineProps> = ({ label, percent }) => {
    if (!label && percent === undefined) return null;
    return (
        <Stack gap={4}>
            {label && (
                <Text size="xs" c="dimmed" className="app-progress-label">
                    <IconLoader2 size={12} stroke={2} className="app-progress-icon" aria-hidden="true" />
                    {label}
                </Text>
            )}
            {percent !== undefined && <Progress value={percent} size="xs" />}
        </Stack>
    );
};
