'use client';

import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { cn } from '@/lib/cn';

export type TabDescriptor<TabId extends string> = {
  id: TabId;
  label: string;
  content: ReactNode;
};

type FeatureTabsProps<TabId extends string> = {
  label: string;
  tabs: readonly TabDescriptor<TabId>[];
  active: TabId;
  onSelect: (id: TabId) => void;
};

export function FeatureTabs<TabId extends string>({
  label,
  tabs,
  active,
  onSelect,
}: FeatureTabsProps<TabId>) {
  const tablistRef = useRef<HTMLDivElement>(null);

  const focusTab = (index: number) => {
    const tablist = tablistRef.current;
    if (tablist === null) {
      return;
    }
    tablist.querySelectorAll<HTMLButtonElement>('[role="tab"]')[index]?.focus();
  };

  const move = (offset: number) => {
    const index = tabs.findIndex((tab) => tab.id === active);
    if (index === -1) {
      return;
    }
    const next = (index + offset + tabs.length) % tabs.length;
    const target = tabs[next];
    if (target !== undefined) {
      onSelect(target.id);
      focusTab(next);
    }
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'ArrowRight') {
      event.preventDefault();
      move(1);
      return;
    }
    if (event.key === 'ArrowLeft') {
      event.preventDefault();
      move(-1);
      return;
    }
    if (event.key === 'Home') {
      event.preventDefault();
      const first = tabs[0];
      if (first !== undefined) {
        onSelect(first.id);
        focusTab(0);
      }
      return;
    }
    if (event.key === 'End') {
      event.preventDefault();
      const last = tabs[tabs.length - 1];
      if (last !== undefined) {
        onSelect(last.id);
        focusTab(tabs.length - 1);
      }
    }
  };

  return (
    <div className="flex flex-col gap-6">
      <div
        ref={tablistRef}
        role="tablist"
        aria-label={label}
        onKeyDown={handleKeyDown}
        className="flex flex-wrap gap-1 border-b border-border"
      >
        {tabs.map((tab) => {
          const selected = tab.id === active;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              id={`agent-tab-${tab.id}`}
              aria-selected={selected}
              aria-controls={`agent-panel-${tab.id}`}
              tabIndex={selected ? 0 : -1}
              onClick={() => onSelect(tab.id)}
              className={cn(
                '-mb-px rounded-t-lg border-b-2 px-4 py-2.5 text-sm font-medium transition-colors duration-150',
                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
                selected
                  ? 'border-accent text-accent'
                  : 'border-transparent text-ink-muted hover:text-ink',
              )}
            >
              {tab.label}
            </button>
          );
        })}
      </div>
      {tabs.map((tab) => (
        <div
          key={tab.id}
          role="tabpanel"
          id={`agent-panel-${tab.id}`}
          aria-labelledby={`agent-tab-${tab.id}`}
          hidden={tab.id !== active}
          className="flex flex-col gap-6"
        >
          {tab.content}
        </div>
      ))}
    </div>
  );
}
