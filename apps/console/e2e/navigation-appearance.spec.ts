import { expect, test, type Page } from '@playwright/test';
import { demoUser, mockAuthApi, requestsTo, userBody, type LoggedRequest } from './support';
import { mockCompanySettingsApi } from './company-settings-fixtures';

type SimulatedAppearance = 'light' | 'dark';

type TrackedWindow = Window & {
  __shellNode?: Element | null;
  __loaderSeen?: boolean;
  __appearanceDeviation?: string | null;
  __coldAppearanceDeviation?: string | null;
  __coldAppearanceFrames?: number;
  __setSimulatedVisibility?: (state: 'visible' | 'hidden') => void;
};

async function trackShellAndAppearance(page: Page, expectedAppearance: SimulatedAppearance) {
  await page.evaluate((expected) => {
    const tracked = window as unknown as TrackedWindow;
    tracked.__shellNode = document.querySelector('aside');
    tracked.__loaderSeen = false;
    tracked.__appearanceDeviation = null;

    const expectedBackground = expected === 'dark' ? 'rgb(9, 9, 11)' : 'rgb(255, 255, 255)';
    const skippedTags = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE']);

    const renderedLoaderVisible = (): boolean => {
      if (document.body === null) {
        return false;
      }
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
        if (!node.nodeValue?.includes('Caricamento in corso')) {
          continue;
        }
        const parent = node.parentElement;
        if (
          parent === null ||
          skippedTags.has(parent.tagName) ||
          parent.closest('template, [hidden], [aria-hidden="true"], .sr-only') !== null ||
          parent.getClientRects().length === 0
        ) {
          continue;
        }
        return true;
      }
      return false;
    };

    const recordDeviation = (reason: string): void => {
      if (tracked.__appearanceDeviation === null) {
        tracked.__appearanceDeviation = reason;
      }
    };

    const sampleAppearance = (): void => {
      const pageAppearance = document.documentElement.getAttribute('data-page-appearance');
      if (pageAppearance !== null && pageAppearance !== expected) {
        recordDeviation(`page-appearance-${pageAppearance}`);
      }
      const themed = document.querySelector('[data-console-theme]');
      const themedMode = themed?.getAttribute('data-console-theme');
      if (themedMode !== null && themedMode !== undefined && themedMode !== expected) {
        recordDeviation(`console-theme-${themedMode}`);
      }
      if (getComputedStyle(document.body).backgroundColor !== expectedBackground) {
        recordDeviation('body-background');
      }
    };

    const observer = new MutationObserver((mutations) => {
      if (renderedLoaderVisible()) {
        tracked.__loaderSeen = true;
      }
      for (const mutation of mutations) {
        if (
          mutation.type === 'attributes' &&
          (mutation.attributeName === 'data-page-appearance' ||
            mutation.attributeName === 'data-console-theme') &&
          mutation.oldValue !== null &&
          mutation.oldValue !== expected
        ) {
          recordDeviation(`transition-from-${mutation.oldValue}`);
        }
      }
      sampleAppearance();
    });
    observer.observe(document.documentElement, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeOldValue: true,
      characterData: true,
    });
    const sampleEveryFrame = (): void => {
      sampleAppearance();
      requestAnimationFrame(sampleEveryFrame);
    };
    requestAnimationFrame(sampleEveryFrame);
  }, expectedAppearance);
}

async function installColdAppearanceTracker(
  page: Page,
  expectedAppearance: SimulatedAppearance,
  preference: 'light' | 'dark' | 'system',
): Promise<void> {
  await page.addInitScript(
    ({ expected, storedPreference }) => {
      window.localStorage.setItem('envai-console-appearance', storedPreference);

      const tracked = window as unknown as TrackedWindow;
      tracked.__coldAppearanceDeviation = null;
      tracked.__coldAppearanceFrames = 0;

      const expectedBackground = expected === 'dark' ? 'rgb(9, 9, 11)' : 'rgb(255, 255, 255)';
      const recordDeviation = (reason: string): void => {
        if (tracked.__coldAppearanceDeviation === null) {
          tracked.__coldAppearanceDeviation = reason;
        }
      };
      const sampleAppearance = (): void => {
        const pageAppearance = document.documentElement.getAttribute('data-page-appearance');
        if (pageAppearance !== null && pageAppearance !== expected) {
          recordDeviation(`page-appearance-${pageAppearance}`);
        }

        const themed = document.querySelector('[data-console-theme]');
        const themedMode = themed?.getAttribute('data-console-theme');
        if (themedMode !== null && themedMode !== undefined && themedMode !== expected) {
          recordDeviation(`console-theme-${themedMode}`);
        }

        if (document.body !== null && document.styleSheets.length > 0) {
          const background = getComputedStyle(document.body).backgroundColor;
          if (background !== expectedBackground) {
            recordDeviation(`body-background-${background}`);
          }
        }
      };

      const observer = new MutationObserver((mutations) => {
        for (const mutation of mutations) {
          if (mutation.type !== 'attributes' || mutation.attributeName === null) {
            continue;
          }
          const currentValue = (mutation.target as Element).getAttribute(mutation.attributeName);
          if (currentValue !== expected) {
            recordDeviation(`${mutation.attributeName}-${currentValue ?? 'missing'}`);
          }
          if (mutation.oldValue !== null && mutation.oldValue !== expected) {
            recordDeviation(`transition-from-${mutation.oldValue}`);
          }
        }
        sampleAppearance();
      });
      observer.observe(document, {
        subtree: true,
        childList: true,
        attributes: true,
        attributeFilter: ['data-page-appearance', 'data-console-theme'],
        attributeOldValue: true,
      });

      const sampleFrame = (): void => {
        tracked.__coldAppearanceFrames = (tracked.__coldAppearanceFrames ?? 0) + 1;
        sampleAppearance();
        requestAnimationFrame(sampleFrame);
      };
      requestAnimationFrame(sampleFrame);
    },
    { expected: expectedAppearance, storedPreference: preference },
  );
}

async function expectColdAppearance(page: Page, expected: SimulatedAppearance): Promise<void> {
  const background = expected === 'dark' ? 'rgb(9, 9, 11)' : 'rgb(255, 255, 255)';
  await expect(page.locator('html')).toHaveAttribute('data-page-appearance', expected);
  await expect(page.locator('body')).toHaveCSS('background-color', background);
  await flushFrames(page);
  await expect
    .poll(() =>
      page.evaluate(() => (window as unknown as TrackedWindow).__coldAppearanceFrames ?? 0),
    )
    .toBeGreaterThan(2);
  expect(
    await page.evaluate(
      () => (window as unknown as TrackedWindow).__coldAppearanceDeviation ?? null,
    ),
  ).toBe(null);
}

async function flushFrames(page: Page): Promise<void> {
  await page.evaluate(
    () =>
      new Promise<void>((resolve) => {
        requestAnimationFrame(() => {
          requestAnimationFrame(() => resolve());
        });
      }),
  );
}

async function routeDelayedSessionCheck(page: Page): Promise<{ requestCount: () => number }> {
  let delayedMeCount = 0;
  await page.route('**/api/v1/auth/me', async (route) => {
    delayedMeCount += 1;
    await new Promise((resolve) => setTimeout(resolve, 500));
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(userBody(demoUser)),
    });
  });
  return { requestCount: () => delayedMeCount };
}

async function installSimulatedVisibility(page: Page): Promise<void> {
  await page.evaluate(() => {
    const tracked = window as unknown as TrackedWindow;
    let simulatedVisibility: 'visible' | 'hidden' = 'visible';
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => simulatedVisibility,
    });
    tracked.__setSimulatedVisibility = (state) => {
      if (simulatedVisibility === state) {
        return;
      }
      simulatedVisibility = state;
      document.dispatchEvent(new Event('visibilitychange', { bubbles: true }));
    };
  });
}

test.describe('persistent navigation and saved appearance', () => {
  test('keeps the prepaint system-light appearance through cold hydration', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await installColdAppearanceTracker(page, 'light', 'system');
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    await expectColdAppearance(page, 'light');
  });

  test('keeps saved light through cold hydration on a dark system', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await installColdAppearanceTracker(page, 'light', 'light');
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    await expectColdAppearance(page, 'light');
  });

  test('keeps saved dark through cold hydration on a light system', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await installColdAppearanceTracker(page, 'dark', 'dark');
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    await expectColdAppearance(page, 'dark');
  });

  test('keeps the shell DOM node and avoids the full-screen loader across navigation with delayed session checks', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();

    await trackShellAndAppearance(page, 'light');

    const delayedMe = await routeDelayedSessionCheck(page);

    await page
      .getByRole('navigation', { name: 'Sezioni della console' })
      .getByRole('link', { name: 'Agenti' })
      .click();

    await expect(page.getByRole('heading', { name: 'Agenti' })).toBeVisible();
    expect(
      await page.evaluate(() => {
        const tracked = window as unknown as TrackedWindow;
        return (
          tracked.__shellNode !== null &&
          tracked.__shellNode !== undefined &&
          tracked.__shellNode.isConnected &&
          tracked.__shellNode === document.querySelector('aside')
        );
      }),
    ).toBe(true);
    await expect.poll(() => delayedMe.requestCount()).toBeGreaterThan(0);
    await flushFrames(page);
    expect(
      await page.evaluate(() => (window as unknown as TrackedWindow).__loaderSeen ?? false),
    ).toBe(false);
    await expect(page.getByText('Caricamento in corso…')).toHaveCount(0);
  });

  test('keeps the manual dark theme stable across navigation without a light flash', async ({
    page,
  }) => {
    await page.addInitScript(() => {
      window.localStorage.setItem('envai-console-appearance', 'dark');
    });
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.locator('html')).toHaveAttribute('data-page-appearance', 'dark');
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    await trackShellAndAppearance(page, 'dark');

    const delayedMe = await routeDelayedSessionCheck(page);

    await page
      .getByRole('navigation', { name: 'Sezioni della console' })
      .getByRole('link', { name: 'Agenti' })
      .click();
    await expect(page.getByRole('heading', { name: 'Agenti' })).toBeVisible();
    await expect.poll(() => delayedMe.requestCount()).toBeGreaterThan(0);
    await flushFrames(page);

    expect(
      await page.evaluate(() => (window as unknown as TrackedWindow).__loaderSeen ?? false),
    ).toBe(false);
    expect(
      await page.evaluate(() => (window as unknown as TrackedWindow).__appearanceDeviation ?? null),
    ).toBe(null);
    await expect(page.locator('html')).toHaveAttribute('data-page-appearance', 'dark');
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
  });

  test('themed static pending surface on a cold dark reload without any javascript bundle', async ({
    page,
  }) => {
    await page.addInitScript(() => {
      window.localStorage.setItem('envai-console-appearance', 'dark');
    });
    await page.route('**/*.js', (route) => route.abort());

    await page.goto('/console/dashboard/');

    await expect(page.locator('html')).toHaveAttribute('data-page-appearance', 'dark');
    await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(9, 9, 11)');
    await expect(page.getByText('Caricamento in corso…')).toBeVisible();
    await expect(page.getByText('Caricamento in corso…').locator('xpath=..')).toHaveCSS(
      'background-color',
      'rgb(24, 24, 27)',
    );
    await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(9, 9, 11)');
  });

  test('persists only the allowlisted manual appearance across navigation and reload', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'light',
    );
    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
    await expect(page.getByRole('button', { name: 'Segui il tema di sistema' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );

    await page
      .getByRole('navigation', { name: 'Sezioni della console' })
      .getByRole('link', { name: 'Agenti' })
      .click();
    await expect(page.getByRole('heading', { name: 'Agenti' })).toBeVisible();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    const stored = await page.evaluate(() => ({
      keys: Object.keys(window.localStorage),
      value: window.localStorage.getItem('envai-console-appearance'),
    }));
    expect(stored).toEqual({ keys: ['envai-console-appearance'], value: 'dark' });

    await page.reload();
    await expect(page.locator('html')).toHaveAttribute('data-page-appearance', 'dark');
    await expect(page.getByRole('switch', { name: 'Tema scuro' })).toBeChecked();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
  });

  test('follows live system changes only in automatic mode and persists the explicit reset', async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
    await expect(page.getByRole('button', { name: 'Segui il tema di sistema' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await page.emulateMedia({ colorScheme: 'light' });
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'light',
    );

    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    await page.emulateMedia({ colorScheme: 'light' });
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    await page.getByRole('button', { name: 'Segui il tema di sistema' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'light',
    );
    expect(await page.evaluate(() => window.localStorage.getItem('envai-console-appearance'))).toBe(
      'system',
    );

    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    await page.reload();
    await expect(page.locator('html')).toHaveAttribute('data-page-appearance', 'dark');
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
    await expect(page.getByRole('button', { name: 'Segui il tema di sistema' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  test('keeps the console usable when browser storage is denied', async ({ page }) => {
    await page.addInitScript(() => {
      const deny = () => {
        throw new Error('storage denied');
      };
      Object.defineProperty(window, 'localStorage', {
        configurable: true,
        get() {
          return {
            getItem: deny,
            setItem: deny,
            removeItem: deny,
            clear: deny,
            key: deny,
            length: 0,
          };
        },
      });
    });
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();

    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );

    await page
      .getByRole('navigation', { name: 'Sezioni della console' })
      .getByRole('link', { name: 'Agenti' })
      .click();
    await expect(page.getByRole('heading', { name: 'Agenti' })).toBeVisible();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'dark',
    );
  });

  test('sends an expired session to the login page when navigation revalidation rejects it', async ({
    page,
  }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();

    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({
          error: { type: 'unauthenticated', message: 'You must be authenticated.' },
        }),
      }),
    );

    await page
      .getByRole('navigation', { name: 'Sezioni della console' })
      .getByRole('link', { name: 'Agenti' })
      .click();

    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('revalidates the session when the page becomes visible again', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();
    const meBefore = requestsTo(requests, '/auth/me').length;

    await installSimulatedVisibility(page);
    await page.evaluate(() => {
      (window as unknown as TrackedWindow).__setSimulatedVisibility?.('hidden');
    });
    await page.evaluate(() => {
      (window as unknown as TrackedWindow).__setSimulatedVisibility?.('visible');
    });

    await expect.poll(() => requestsTo(requests, '/auth/me').length).toBeGreaterThan(meBefore);
  });

  test('sends an expired session to the login page when the revalidation on resumed visibility rejects it', async ({
    page,
  }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });

    await page.goto('/console/dashboard/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica' })).toBeVisible();

    await installSimulatedVisibility(page);
    await page.route('**/api/v1/auth/me', (route) =>
      route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({
          error: { type: 'unauthenticated', message: 'You must be authenticated.' },
        }),
      }),
    );

    await page.evaluate(() => {
      (window as unknown as TrackedWindow).__setSimulatedVisibility?.('hidden');
    });
    await page.evaluate(() => {
      (window as unknown as TrackedWindow).__setSimulatedVisibility?.('visible');
    });

    await expect(page).toHaveURL(/\/console\/login\/?$/);
  });

  test('renders non-project pages with the persistent shell and no project scope', async ({
    page,
  }) => {
    await mockCompanySettingsApi(page, { projects: [] });

    await page.goto('/console/account/');
    await expect(page.getByRole('heading', { level: 1, name: 'Panoramica account' })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Sezioni della console' })).toBeVisible();
    await expect(page.getByText('Nessun progetto disponibile')).toHaveCount(0);

    await page.goto('/console/projects/new/');
    await expect(page.getByRole('heading', { name: 'Nuovo progetto' })).toBeVisible();
    await expect(page.getByLabel('Nome del progetto')).toBeEnabled();

    await page.goto('/console/settings/company/');
    await expect(
      page.getByRole('heading', { level: 1, name: 'Impostazioni aziendali' }),
    ).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Sezioni della console' })).toBeVisible();
    await expect(page.getByText('Nessun progetto disponibile')).toHaveCount(0);
  });
});
