'use client';

import { Monitor, Moon, Sun } from 'lucide-react';
import { useTranslations } from 'next-intl';
import type { Appearance } from '@/lib/theme/appearance';

export function ThemeModeToggle({
  mode,
  onModeChange,
  automatic,
  onAutomatic,
}: {
  mode: Appearance;
  onModeChange: (mode: Appearance) => void;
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
