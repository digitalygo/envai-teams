import {
  consoleBasePath,
  isPublicConsolePath,
  publicConsolePaths,
} from '@/lib/navigation/console-paths';

export const appearancePreferenceValues = ['light', 'dark', 'system'] as const;

export type AppearancePreference = (typeof appearancePreferenceValues)[number];

export type Appearance = 'light' | 'dark';

export const appearanceStorageKey = 'envai-console-appearance';

export const appearanceDocumentAttribute = 'data-page-appearance';

export function parseAppearancePreference(value: string | null): AppearancePreference | null {
  return appearancePreferenceValues.find((candidate) => candidate === value) ?? null;
}

export function resolveAppearance(
  preference: AppearancePreference,
  system: Appearance,
): Appearance {
  return preference === 'system' ? system : preference;
}

export function appearanceForPath(
  pathname: string,
  preference: AppearancePreference,
  system: Appearance,
): Appearance {
  return isPublicConsolePath(pathname) ? 'light' : resolveAppearance(preference, system);
}

type AppearanceListener = () => void;

const appearanceListeners = new Set<AppearanceListener>();

let memoryPreference: AppearancePreference | null = null;
let memoryOnly = false;

export function subscribeAppearance(listener: AppearanceListener): () => void {
  appearanceListeners.add(listener);
  return () => {
    appearanceListeners.delete(listener);
  };
}

export function currentAppearancePreference(): AppearancePreference {
  if (memoryOnly) {
    return memoryPreference ?? 'system';
  }
  if (typeof window === 'undefined') {
    return 'system';
  }
  try {
    return parseAppearancePreference(window.localStorage.getItem(appearanceStorageKey)) ?? 'system';
  } catch {
    return memoryPreference ?? 'system';
  }
}

export function setAppearancePreference(preference: AppearancePreference): void {
  memoryPreference = preference;
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(appearanceStorageKey, preference);
      memoryOnly = false;
    } catch {
      memoryOnly = true;
    }
  }
  for (const listener of appearanceListeners) {
    listener();
  }
}

export const appearanceBootScript = `(function () {
  try {
    var path = location.pathname.replace(/\\/+$/, '');
    if (path === ${JSON.stringify(consoleBasePath)}) {
      path = '';
    } else if (path.indexOf(${JSON.stringify(`${consoleBasePath}/`)}) === 0) {
      path = path.slice(${consoleBasePath.length});
    }
    if (path === '') {
      path = '/';
    }
    var appearance = 'light';
    if (${JSON.stringify(publicConsolePaths)}.indexOf(path) === -1) {
      var preference = 'system';
      try {
        preference = localStorage.getItem(${JSON.stringify(appearanceStorageKey)}) || 'system';
      } catch (storageError) {}
      if (preference !== 'light' && preference !== 'dark') {
        preference = 'system';
      }
      if (preference === 'system') {
        var media = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
        appearance = !media || media.matches ? 'dark' : 'light';
      } else {
        appearance = preference;
      }
    }
    document.documentElement.setAttribute(${JSON.stringify(appearanceDocumentAttribute)}, appearance);
  } catch (error) {}
})();`;
