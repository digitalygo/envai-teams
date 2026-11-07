import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  appearanceBootScript,
  appearanceDocumentAttribute,
  appearancePreferenceValues,
  appearanceStorageKey,
  currentAppearancePreference,
  parseAppearancePreference,
  resolveAppearance,
  setAppearancePreference,
  subscribeAppearance,
  appearanceForPath,
} from '@/lib/theme/appearance';

function runBootScript(pathname: string): string {
  window.history.replaceState(null, '', pathname);
  new Function(appearanceBootScript)();
  return document.documentElement.getAttribute(appearanceDocumentAttribute) ?? '';
}

function stubMatchMedia(matches: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({
      matches,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, '', '/console/');
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe('appearance preference parsing', () => {
  it('accepts exactly the allowlisted preferences', () => {
    expect(parseAppearancePreference('light')).toBe('light');
    expect(parseAppearancePreference('dark')).toBe('dark');
    expect(parseAppearancePreference('system')).toBe('system');
    expect(appearancePreferenceValues).toEqual(['light', 'dark', 'system']);
  });

  it('rejects unknown stored values', () => {
    expect(parseAppearancePreference('auto')).toBeNull();
    expect(parseAppearancePreference('DARK')).toBeNull();
    expect(parseAppearancePreference('')).toBeNull();
    expect(parseAppearancePreference(null)).toBeNull();
  });
});

describe('appearance resolution', () => {
  it('follows the system only in automatic mode', () => {
    expect(resolveAppearance('system', 'dark')).toBe('dark');
    expect(resolveAppearance('system', 'light')).toBe('light');
    expect(resolveAppearance('dark', 'light')).toBe('dark');
    expect(resolveAppearance('light', 'dark')).toBe('light');
  });

  it('keeps public console paths on the light design', () => {
    expect(appearanceForPath('/console/login/', 'dark', 'dark')).toBe('light');
    expect(appearanceForPath('/console/register/', 'dark', 'dark')).toBe('light');
    expect(appearanceForPath('/console/verify-email/', 'dark', 'dark')).toBe('light');
    expect(appearanceForPath('/console/invitations/accept/', 'dark', 'dark')).toBe('light');
    expect(appearanceForPath('/console/', 'dark', 'dark')).toBe('light');
  });

  it('resolves management paths from the preference', () => {
    expect(appearanceForPath('/console/dashboard/', 'dark', 'light')).toBe('dark');
    expect(appearanceForPath('/console/settings/company/', 'light', 'dark')).toBe('light');
    expect(appearanceForPath('/console/settings/company/billing/', 'system', 'dark')).toBe('dark');
  });
});

describe('appearance preference store', () => {
  it('defaults to system without writing to storage', () => {
    expect(currentAppearancePreference()).toBe('system');
    expect(window.localStorage.getItem(appearanceStorageKey)).toBeNull();
    expect(window.localStorage).toHaveLength(0);
  });

  it('persists allowlisted choices and the explicit system reset', () => {
    setAppearancePreference('dark');
    expect(currentAppearancePreference()).toBe('dark');
    expect(window.localStorage.getItem(appearanceStorageKey)).toBe('dark');

    setAppearancePreference('light');
    expect(currentAppearancePreference()).toBe('light');
    expect(window.localStorage.getItem(appearanceStorageKey)).toBe('light');

    setAppearancePreference('system');
    expect(currentAppearancePreference()).toBe('system');
    expect(window.localStorage.getItem(appearanceStorageKey)).toBe('system');
    expect(window.localStorage).toHaveLength(1);
  });

  it('falls back to system when the stored value is invalid', () => {
    window.localStorage.setItem(appearanceStorageKey, 'neon');
    expect(currentAppearancePreference()).toBe('system');
  });

  it('keeps the manual choice in memory when storage is denied', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });

    expect(currentAppearancePreference()).toBe('system');
    expect(() => setAppearancePreference('dark')).not.toThrow();
    expect(currentAppearancePreference()).toBe('dark');

    vi.restoreAllMocks();
    setAppearancePreference('system');
    window.localStorage.clear();
  });

  it('notifies subscribers until they unsubscribe', () => {
    const first = vi.fn();
    const second = vi.fn();
    const unsubscribeFirst = subscribeAppearance(first);
    subscribeAppearance(second);

    setAppearancePreference('dark');
    expect(first).toHaveBeenCalledTimes(1);
    expect(second).toHaveBeenCalledTimes(1);

    unsubscribeFirst();
    setAppearancePreference('light');
    expect(first).toHaveBeenCalledTimes(1);
    expect(second).toHaveBeenCalledTimes(2);
  });
});

describe('appearance boot script', () => {
  it('restores a stored manual theme on management paths before paint', () => {
    window.localStorage.setItem(appearanceStorageKey, 'dark');
    stubMatchMedia(false);
    expect(runBootScript('/console/dashboard/')).toBe('dark');
    expect(runBootScript('/console/team/test/')).toBe('dark');
  });

  it('restores a stored light theme against a dark system', () => {
    window.localStorage.setItem(appearanceStorageKey, 'light');
    stubMatchMedia(true);
    expect(runBootScript('/console/api-keys/')).toBe('light');
  });

  it('keeps the public pages on the light design', () => {
    window.localStorage.setItem(appearanceStorageKey, 'dark');
    stubMatchMedia(true);
    expect(runBootScript('/console/')).toBe('light');
    expect(runBootScript('/console')).toBe('light');
    expect(runBootScript('/console/login/')).toBe('light');
    expect(runBootScript('/console/register/')).toBe('light');
    expect(runBootScript('/console/verify-email/')).toBe('light');
    expect(runBootScript('/console/invitations/accept/')).toBe('light');
  });

  it('follows the live system preference only in automatic mode', () => {
    window.localStorage.setItem(appearanceStorageKey, 'system');
    stubMatchMedia(true);
    expect(runBootScript('/console/settings/company/billing/')).toBe('dark');
    stubMatchMedia(false);
    expect(runBootScript('/console/settings/company/billing/')).toBe('light');
  });

  it('treats invalid stored data as automatic mode', () => {
    window.localStorage.setItem(appearanceStorageKey, '{"theme":"dark"}');
    stubMatchMedia(false);
    expect(runBootScript('/console/dashboard/')).toBe('light');
  });

  it('survives storage denial with the automatic fallback', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    stubMatchMedia(true);
    expect(runBootScript('/console/dashboard/')).toBe('dark');
  });
});
