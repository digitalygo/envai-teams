'use client';

import { ContextSelectors } from '@/components/shell/context-selectors';
import { ThemeModeToggle, type ConsoleThemeMode } from '@/components/shell/theme-mode-toggle';

export function ShellHeader({
  themeMode,
  onThemeModeChange,
  automaticTheme,
  onAutomaticTheme,
}: {
  themeMode: ConsoleThemeMode;
  onThemeModeChange: (mode: ConsoleThemeMode) => void;
  automaticTheme: boolean;
  onAutomaticTheme: () => void;
}) {
  return (
    <header className="sticky top-0 z-10 border-b border-border bg-surface/95">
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
