'use client';

import { useSyncExternalStore } from 'react';
import { Monitor, Moon, Sun } from 'lucide-react';
import { useTranslations } from 'next-intl';

export type ConsoleThemeMode = 'light' | 'dark';

function subscribeSystemTheme(onChange: () => void) {
  if (typeof window.matchMedia !== 'function') return () => {};
  const query = window.matchMedia('(prefers-color-scheme: dark)');
  query.addEventListener('change', onChange);
  return () => query.removeEventListener('change', onChange);
}

function readSystemTheme(): ConsoleThemeMode {
  return typeof window.matchMedia !== 'function' ||
    window.matchMedia('(prefers-color-scheme: dark)').matches
    ? 'dark'
    : 'light';
}

export function useSystemConsoleTheme(): ConsoleThemeMode {
  return useSyncExternalStore(subscribeSystemTheme, readSystemTheme, () => 'dark');
}

export function ThemeModeToggle({
  mode,
  onModeChange,
  automatic,
  onAutomatic,
}: {
  mode: ConsoleThemeMode;
  onModeChange: (mode: ConsoleThemeMode) => void;
  automatic: boolean;
  onAutomatic: () => void;
}) {
  const t = useTranslations('shell.theme');
  const dark = mode === 'dark';
  const Icon = dark ? Sun : Moon;

  return (
    <div data-console-theme-control="true" className="flex shrink-0 items-center">
      <button
        type="button"
        aria-pressed={automatic}
        aria-label={t('systemLabel')}
        title={t('systemLabel')}
        onClick={onAutomatic}
        className="flex size-11 items-center justify-center rounded-lg text-ink-muted hover:bg-surface-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent aria-pressed:text-accent"
      >
        <Monitor aria-hidden="true" className="size-4" strokeWidth={1.5} />
      </button>
      <button
        type="button"
        role="switch"
        aria-checked={dark}
        aria-label={t('darkLabel')}
        title={t(dark ? 'switchToLight' : 'switchToDark')}
        onClick={() => onModeChange(dark ? 'light' : 'dark')}
        className="flex size-11 shrink-0 items-center justify-center rounded-lg text-ink-muted transition-colors hover:bg-surface-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
      >
        <Icon aria-hidden="true" className="size-4" strokeWidth={1.5} />
      </button>
    </div>
  );
}
