import React, { useEffect, useRef } from 'react';
import { Box, ScrollArea, Text } from '@mantine/core';

/** One line of a run, with the level the presenter gave it. */
export type LogLevel = 'plain' | 'ok' | 'fail' | 'warn' | 'info' | 'step' | 'detail' | 'fault';

export interface LogEntry {
    level: LogLevel;
    text: string;
}

export interface LogViewProps {
    entries: LogEntry[];
    /** Height of the scroll area; the view keeps the newest line in sight. */
    height?: number;
    /** Shown instead of the lines while the list is empty. */
    emptyText?: string;
}

const LEVEL_COLOURS: Record<LogLevel, string | undefined> = {
    plain: undefined,
    ok: 'var(--mantine-color-teal-text)',
    fail: 'var(--mantine-color-error)',
    warn: 'var(--mantine-color-warning)',
    info: 'var(--mantine-color-dimmed)',
    step: undefined,
    detail: 'var(--mantine-color-dimmed)',
    fault: 'var(--mantine-color-error)',
};

/**
 * The run log as a window shows it: one line per event, coloured by level and
 * kept scrolled to the newest one. It is the same text the run writes to
 * launcher.txt, not a second narration.
 */
export const LogView: React.FC<LogViewProps> = ({ entries, height = 260, emptyText }) => {
    const viewport = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const element = viewport.current;
        if (element) element.scrollTop = element.scrollHeight;
    }, [entries]);

    return (
        <ScrollArea h={height} viewportRef={viewport} type="auto" className="app-log">
            <Box py={4} px="xs">
                {entries.length === 0 && emptyText ? (
                    <Text size="xs" c="dimmed">
                        {emptyText}
                    </Text>
                ) : (
                    entries.map((entry, index) => (
                        <Text
                            key={index}
                            size="xs"
                            className="app-log-line"
                            style={{ color: LEVEL_COLOURS[entry.level] }}
                        >
                            {entry.text}
                        </Text>
                    ))
                )}
            </Box>
        </ScrollArea>
    );
};
