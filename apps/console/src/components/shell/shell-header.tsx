'use client';

import { ContextSelectors } from '@/components/shell/context-selectors';
import { ThemeModeToggle } from '@/components/shell/theme-mode-toggle';
import type { Appearance } from '@/lib/theme/appearance';

export function ShellHeader({
  themeMode,
  onThemeModeChange,
  automaticTheme,
  onAutomaticTheme,
}: {
  themeMode: Appearance;
  onThemeModeChange: (mode: Appearance) => void;
  automaticTheme: boolean;
  onAutomaticTheme: () => void;
}) {
  return (
    <header
      data-management-header=""
      className="sticky top-0 z-10 border-b border-border bg-surface/95"
    >
      <div className="flex min-w-0 items-center justify-between gap-2 px-4 py-3 sm:px-6 lg:px-10">
        <div className="min-w-0 flex-1">
          <ContextSelectors />
        </div>
        <ThemeModeToggle
          mode={themeMode}
          onModeChange={onThemeModeChange}
          automatic={automaticTheme}
          onAutomatic={onAutomaticTheme}
        />
      </div>
    </header>
  );
}
