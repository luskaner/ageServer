import React from 'react';
import { Select } from '@mantine/core';

/**
 * How the interface words the values a setting accepts. The stored value never
 * changes: only the label the dropdown shows.
 */
export const CHOICE_LABELS: Record<string, string> = {
    auto: 'Automatic',
    true: 'Yes',
    false: 'No',
    required: 'As required',
    local: 'Local',
    user: 'User',
    steam: 'Steam',
    msstore: 'Microsoft Store',
    steam_crossover: 'Steam (CrossOver)',
    steam_wine: 'Steam (Wine)',
};

/** The label of one stored choice, or the value itself when it has no wording. */
export function choiceLabel(value: string): string {
    return CHOICE_LABELS[value] ?? value;
}

/** Dropdown entries for the given stored values, in the same order. */
export function choiceOptions(values: readonly string[]): { value: string; label: string }[] {
    return values.map((value) => ({ value, label: choiceLabel(value) }));
}

export interface ChoiceSelectProps {
    value: string;
    onChange: (value: string) => void;
    /** The stored values the setting accepts. */
    options: readonly string[];
    width?: number | string;
    ariaLabel?: string;
    disabled?: boolean;
}

/**
 * Select for a setting with a fixed set of stored values. A value copied from
 * another platform that this one does not offer stays visible, so the error
 * names the value instead of the select showing nothing.
 */
export const ChoiceSelect: React.FC<ChoiceSelectProps> = ({
    value,
    onChange,
    options,
    width = 220,
    ariaLabel,
    disabled = false,
}) => {
    const data =
        !value || options.includes(value)
            ? choiceOptions(options)
            : [...choiceOptions(options), { value, label: value }];
    return (
        <Select
            data={data}
            value={value}
            onChange={(next) => onChange(next ?? '')}
            allowDeselect={false}
            aria-label={ariaLabel}
            disabled={disabled}
            w={width}
        />
    );
};
