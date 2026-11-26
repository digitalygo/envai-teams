import { act, render } from '@testing-library/react';
import { hydrateRoot, type Root } from 'react-dom/client';
import { renderToString } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppearanceBoundary } from '@/components/theme/appearance-boundary';
import {
  appearanceDocumentAttribute,
  appearanceStorageKey,
  setAppearancePreference,
} from '@/lib/theme/appearance';

const navigation = vi.hoisted(() => ({
  pathname: '/console/dashboard/',
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn(), prefetch: vi.fn(), back: vi.fn() }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => new URLSearchParams(''),
}));

function documentAppearance(): string {
  return document.documentElement.getAttribute(appearanceDocumentAttribute) ?? '';
}

function stubMatchMedia(initialDark: boolean) {
  let dark = initialDark;
  const listeners = new Set<() => void>();
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({
      get matches() {
        return dark;
      },
      addEventListener: (_event: string, callback: () => void) => listeners.add(callback),
      removeEventListener: (_event: string, callback: () => void) => listeners.delete(callback),
    })),
  );
  return {
    setDark(next: boolean) {
      dark = next;
      act(() => {
        listeners.forEach((listener) => listener());
      });
    },
  };
}

beforeEach(() => {
  window.localStorage.clear();
  document.documentElement.removeAttribute(appearanceDocumentAttribute);
  navigation.pathname = '/console/dashboard/';
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
  document.documentElement.removeAttribute(appearanceDocumentAttribute);
});

describe('AppearanceBoundary', () => {
  it.each([
    {
      name: 'system light',
      preference: 'system',
      systemDark: false,
      prepaintedAppearance: 'light',
    },
    {
      name: 'saved light on a dark system',
      preference: 'light',
      systemDark: true,
      prepaintedAppearance: 'light',
    },
    {
      name: 'saved dark on a light system',
      preference: 'dark',
      systemDark: false,
      prepaintedAppearance: 'dark',
    },
  ])(
    'preserves the prepainted appearance for $name through server rendering and hydration',
    async ({ preference, systemDark, prepaintedAppearance }) => {
      window.localStorage.setItem(appearanceStorageKey, preference);
      stubMatchMedia(systemDark);

      const serverMarkup = renderToString(<AppearanceBoundary />);
      const container = document.createElement('div');
      container.innerHTML = serverMarkup;
      document.body.append(container);
      document.documentElement.setAttribute(appearanceDocumentAttribute, prepaintedAppearance);

      const appearanceMutations: Array<{ previous: string | null; current: string | null }> = [];
      const recordAppearanceMutations = (mutations: MutationRecord[]) => {
        for (const mutation of mutations) {
          appearanceMutations.push({
            previous: mutation.oldValue,
            current: (mutation.target as HTMLElement).getAttribute(appearanceDocumentAttribute),
          });
        }
      };
      const observer = new MutationObserver(recordAppearanceMutations);
      observer.observe(document.documentElement, {
        attributes: true,
        attributeFilter: [appearanceDocumentAttribute],
        attributeOldValue: true,
      });
      let root: Root | null = null;

      try {
        await act(async () => {
          root = hydrateRoot(container, <AppearanceBoundary />);
        });
        await act(async () => {
          await Promise.resolve();
        });
        recordAppearanceMutations(observer.takeRecords());

        expect(documentAppearance()).toBe(prepaintedAppearance);
        expect(
          appearanceMutations.every(
            ({ previous, current }) =>
              current === prepaintedAppearance &&
              (previous === null || previous === prepaintedAppearance),
          ),
        ).toBe(true);
      } finally {
        observer.disconnect();
        if (root !== null) {
          await act(async () => root?.unmount());
        }
        container.remove();
      }
    },
  );

  it('applies the stored manual theme on management paths', () => {
    window.localStorage.setItem(appearanceStorageKey, 'dark');
    stubMatchMedia(false);
    render(<AppearanceBoundary />);

    expect(documentAppearance()).toBe('dark');
  });

  it('keeps public pages on the light design with a stored dark theme', () => {
    window.localStorage.setItem(appearanceStorageKey, 'dark');
    stubMatchMedia(true);
    navigation.pathname = '/console/login/';
    const { unmount } = render(<AppearanceBoundary />);

    expect(documentAppearance()).toBe('light');

    unmount();
    navigation.pathname = '/console/dashboard/';
    render(<AppearanceBoundary />);
    expect(documentAppearance()).toBe('dark');
  });

  it('follows live system changes only in automatic mode', () => {
    const media = stubMatchMedia(false);
    render(<AppearanceBoundary />);
    expect(documentAppearance()).toBe('light');

    media.setDark(true);
    expect(documentAppearance()).toBe('dark');

    act(() => {
      setAppearancePreference('light');
    });
    expect(documentAppearance()).toBe('light');

    media.setDark(false);
    media.setDark(true);
    expect(documentAppearance()).toBe('light');

    act(() => {
      setAppearancePreference('system');
    });
    expect(documentAppearance()).toBe('dark');
  });

  it('keeps the manual theme across pathname changes and a fresh boundary mount', () => {
    const media = stubMatchMedia(false);
    act(() => {
      setAppearancePreference('dark');
    });
    const { unmount } = render(<AppearanceBoundary />);
    expect(documentAppearance()).toBe('dark');

    navigation.pathname = '/console/settings/company/';
    media.setDark(false);
    render(<AppearanceBoundary />);
    expect(documentAppearance()).toBe('dark');

    unmount();
    navigation.pathname = '/console/workspace/';
    render(<AppearanceBoundary />);
    expect(documentAppearance()).toBe('dark');
  });

  it('falls back to the automatic appearance when storage is denied', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    stubMatchMedia(true);
    expect(() => render(<AppearanceBoundary />)).not.toThrow();

    expect(documentAppearance()).toBe('dark');
  });
});
