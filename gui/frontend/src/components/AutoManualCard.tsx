import React, { useEffect, useRef } from 'react';
import { Box, Switch } from '@mantine/core';
import { useDisclosure } from '@mantine/hooks';
import { SettingCard, SettingCardProps } from './SettingCard';

/** What the control for the manual value receives from the card. */
export interface ManualValueProps {
    value: string;
    onChange: (value: string) => void;
    disabled?: boolean;
}

export interface AutoManualCardProps extends Omit<
    SettingCardProps,
    'control' | 'children' | 'expanded' | 'onToggle' | 'details'
> {
    /** Current setting value: the automatic one, or the custom one. */
    value: string;
    onChange: (value: string) => void;
    /** Value that stands for automatic detection (default: 'auto'). */
    automaticValue?: string;
    /** Whether `value` is an automatic one (default: `value === automaticValue`). */
    isAutomatic?: (value: string) => boolean;
    /**
     * What the switch turns on: automatic detection (the server configurator's
     * `auto`/manual rows) or the custom value (the launcher configurator's
     * Automatic/Custom rows, where the switch itself means custom).
     */
    switchOn?: 'automatic' | 'custom';
    /** Labels for the switch's on and off states. */
    labels?: [string, string];
    /** Called after the switch changes the mode, so the new value is validated. */
    onCommit?: () => void;
    disabled?: boolean;
    /** Content shown under the row while the automatic value is in use. */
    automaticContent?: React.ReactNode;
    /** Renders the control for the custom value, revealed while it is in use. */
    children: (manual: ManualValueProps) => React.ReactNode;
}

/**
 * Setting row for a value that can be automatic or chosen by hand: a switch
 * turns one of the two modes on and the custom value sits in the collapsible
 * area the card opens when it is the one in use. With `switchOn="custom"` the
 * switch is on exactly when the value is not the automatic one, which is how
 * the launcher configurator reads "Custom".
 */
export const AutoManualCard: React.FC<AutoManualCardProps> = ({
    value,
    onChange,
    automaticValue = 'auto',
    isAutomatic,
    switchOn = 'automatic',
    labels,
    onCommit,
    disabled = false,
    automaticContent,
    children,
    ...cardProps
}) => {
    const automatic = isAutomatic ? isAutomatic(value) : value === automaticValue;
    // What was entered by hand is kept aside while automatic is on, so turning
    // it off again restores it; the automatic choice is kept the same way when
    // the switch means custom.
    const lastManualValue = useRef(automatic ? '' : value);
    const lastAutomaticValue = useRef(automatic ? value : automaticValue);
    // With automatic detection there is nothing to reveal, so the card only
    // opens while a manual value is in use (and starts open then).
    const [expanded, handlers] = useDisclosure(!automatic && !disabled);
    const closeDetails = handlers.close;

    useEffect(() => {
        if (!automatic) lastManualValue.current = value;
        else lastAutomaticValue.current = value;
    }, [automatic, value]);

    // Turning the setting off (Internet access, custom files) takes the whole
    // card away: its details close instead of staying open behind a row that
    // can no longer be clicked.
    useEffect(() => {
        if (disabled) closeDetails();
    }, [disabled, closeDetails]);

    const setAutomatic = (nextAutomatic: boolean) => {
        if (nextAutomatic) {
            onChange(lastAutomaticValue.current || automaticValue);
            handlers.close();
        } else {
            onChange(lastManualValue.current);
            handlers.open();
        }
        onCommit?.();
    };

    const [onLabel, offLabel] =
        labels ?? (switchOn === 'custom' ? ['Custom', 'Automatic'] : ['Automatic', 'Manual']);
    const checked = switchOn === 'custom' ? !automatic : automatic;

    return (
        <SettingCard
            {...cardProps}
            disabled={disabled}
            control={
                <Box onClick={(event) => event.stopPropagation()}>
                    <Switch
                        checked={checked}
                        onChange={(event) =>
                            setAutomatic(
                                switchOn === 'custom'
                                    ? !event.currentTarget.checked
                                    : event.currentTarget.checked,
                            )
                        }
                        label={checked ? onLabel : offLabel}
                        labelPosition="left"
                        withThumbIndicator={false}
                        disabled={disabled}
                    />
                </Box>
            }
            expanded={expanded && !automatic}
            onToggle={automatic ? undefined : handlers.toggle}
            children={automatic ? automaticContent : undefined}
            details={children({ value: automatic ? '' : value, onChange, disabled })}
        />
    );
};
