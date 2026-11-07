'use client';

import { useSyncExternalStore } from 'react';
import {
  currentAppearancePreference,
  resolveAppearance,
  subscribeAppearance,
  type Appearance,
  type AppearancePreference,
} from '@/lib/theme/appearance';

const systemDarkQuery = '(prefers-color-scheme: dark)';

function subscribeSystemAppearance(onChange: () => void): () => void {
  if (typeof window.matchMedia !== 'function') {
    return () => {};
  }
  const query = window.matchMedia(systemDarkQuery);
  query.addEventListener('change', onChange);
  return () => query.removeEventListener('change', onChange);
}

export function readSystemAppearance(): Appearance {
  return typeof window.matchMedia !== 'function' || window.matchMedia(systemDarkQuery).matches
    ? 'dark'
    : 'light';
}

export function useSystemAppearance(): Appearance {
  return useSyncExternalStore(subscribeSystemAppearance, readSystemAppearance, () => 'dark');
}

export function useAppearancePreference(): AppearancePreference {
  return useSyncExternalStore(subscribeAppearance, currentAppearancePreference, () => 'system');
}

export function useResolvedAppearance(): Appearance {
  const preference = useAppearancePreference();
  const system = useSystemAppearance();
  return resolveAppearance(preference, system);
}
