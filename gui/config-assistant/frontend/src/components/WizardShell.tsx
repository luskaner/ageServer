import React from "react";
import { Text } from "@mantine/core";
import { AppBrand } from "@ageserver/ui";
import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCircleDashed,
  IconCircleMinus,
  IconFlag3,
} from "@tabler/icons-react";
import type { Step } from "../api";

const ICONS: Record<string, typeof IconCircleDashed> = {
  done: IconCircleCheck,
  active: IconFlag3,
  skipped: IconCircleMinus,
  failed: IconAlertTriangle,
  pending: IconCircleDashed,
};

type Props = {
  steps: Step[];
  page: number;
  onSelect: (index: number) => void;
  title: string;
  subtitle: string;
  version: string;
  targetName: string;
  actions?: React.ReactNode;
  footer?: React.ReactNode;
  children: React.ReactNode;
};

/**
 * The frame of the assistant: the steps on the left, the page on the right and
 * the way forward at the bottom. It is the same WinUI navigation shape the
 * launcher and the configurators use, built from the shared kit's AppBrand and
 * tokens, so the four windows read as one application.
 *
 * The rail is navigation, not progress: the page being read is the only active
 * item and keeps a finished or failed mark when it has one.
 */
export function WizardShell({
  steps,
  page,
  onSelect,
  title,
  subtitle,
  version,
  targetName,
  actions,
  footer,
  children,
}: Props) {
  return (
    <div className="wizard-shell">
      <aside className="wizard-rail">
        <AppBrand product="Configuration Assistant" className="wizard-brand" />

        <nav className="wizard-nav">
          {steps.map((step, index) => {
            const state =
              index === page
                ? step.state === "failed" || step.state === "done" || step.state === "skipped"
                  ? step.state
                  : "active"
                : step.state === "active"
                  ? "pending"
                  : step.state;
            const Icon = ICONS[state] ?? IconCircleDashed;
            return (
              <button
                key={step.id}
                type="button"
                className="wizard-nav-item"
                data-state={index === page ? "active" : state}
                onClick={() => onSelect(index)}
                title={step.hint}
                aria-current={index === page ? "page" : undefined}
              >
                <span className="wizard-nav-icon" aria-hidden="true">
                  <Icon size={18} stroke={1.7} />
                </span>
                <span className="wizard-nav-body">
                  <span className="wizard-nav-label">{step.label}</span>
                  {step.note ? <span className="wizard-nav-note">{step.note}</span> : null}
                </span>
              </button>
            );
          })}
        </nav>

        <div className="wizard-rail-footer">
          <Text size="xs" c="dimmed">
            {targetName} target
          </Text>
          <Text size="xs" c="dimmed">
            {/^\d/.test(version) ? `v${version}` : "dev build"}
          </Text>
        </div>
      </aside>

      <div className="wizard-main">
        <header className="wizard-header">
          <div style={{ minWidth: 0 }}>
            <h1 className="app-page-title">{title}</h1>
            <Text size="xs" c="dimmed" className="wizard-header-subtitle">
              {subtitle}
            </Text>
          </div>
          {actions}
        </header>
        <div className="wizard-body">{children}</div>
        {footer ? <footer className="wizard-footer">{footer}</footer> : null}
      </div>
    </div>
  );
}
