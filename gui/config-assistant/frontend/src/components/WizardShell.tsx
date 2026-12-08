import React, { useEffect, useRef } from "react";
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

const STATE_LABELS: Record<string, string> = {
  done: "done",
  skipped: "skipped",
  failed: "failed",
  pending: "pending",
};

type Props = {
  steps: Step[];
  page: number;
  canAdvance: boolean;
  onSelect: (index: number) => void;
  title: string;
  subtitle: string;
  version: string;
  actions?: React.ReactNode;
  footer?: React.ReactNode;
  children: React.ReactNode;
};

/**
 * The frame of the assistant: the steps on the left, the page on the right and
 * the way forward at the bottom.
 *
 * The rail is navigation, not progress: the step being read is the only active
 * item and keeps a finished or failed mark when it has one. The active row
 * carries "step x of y", so the rail still says where the run is without a
 * separate progress bar.
 */
export function WizardShell({
  steps,
  page,
  canAdvance,
  onSelect,
  title,
  subtitle,
  version,
  actions,
  footer,
  children,
}: Props) {
  const bodyRef = useRef<HTMLDivElement>(null);

  // Each step opens at its own top: the previous page's scroll position would
  // otherwise hide the heading of the page the rail just moved to.
  useEffect(() => {
    bodyRef.current?.scrollTo({ top: 0 });
  }, [page]);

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
            const meta =
              index === page ? `step ${index + 1} of ${steps.length}` : (STATE_LABELS[state] ?? "pending");
            // Forward navigation is sequential: only the next page is reachable,
            // and only after the current one is done. Every earlier page stays
            // available for a jump back.
            const locked = index > page + 1 || (index === page + 1 && !canAdvance);
            return (
              <button
                key={step.id}
                type="button"
                className="wizard-nav-item"
                data-state={index === page ? "active" : state}
                data-locked={locked ? "true" : undefined}
                tabIndex={locked ? -1 : undefined}
                aria-disabled={locked || undefined}
                onClick={() => {
                  if (!locked) {
                    onSelect(index);
                  }
                }}
                title={step.note || step.hint}
                aria-current={index === page ? "page" : undefined}
              >
                <span className="wizard-nav-icon" aria-hidden="true">
                  <Icon size={18} stroke={1.7} />
                </span>
                <span className="wizard-nav-body">
                  <span className="wizard-nav-label">{step.label}</span>
                  <span className="wizard-nav-meta">{meta}</span>
                </span>
              </button>
            );
          })}
        </nav>

        <div className="wizard-rail-footer">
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
        <div className="wizard-body" ref={bodyRef}>
          {children}
        </div>
        {footer ? <footer className="wizard-footer">{footer}</footer> : null}
      </div>
    </div>
  );
}
