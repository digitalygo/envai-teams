import { expect, test } from '@playwright/test';
import { demoCompany, demoProject, demoUser, mockAuthApi, mockManagementApi } from './support';

const png1x1Base64 =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=';

test.describe('Immagini e generatore', () => {
  test('mostra storico, filtri, dettaglio, favicon, titolo esatto e generatore fail-closed', async ({
    page,
    request,
  }) => {
    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    const pastExpiry = new Date(Date.now() - 60 * 60 * 1000).toISOString();

    const primaryRow = {
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      project_id: demoProject.id,
      model: 'google/nano-banana-2',
      provider: 'replicate',
      status: 'succeeded',
      created_at: '2026-11-23T10:00:00+00:00',
      submitted_at: '2026-11-23T10:00:02+00:00',
      completed_at: '2026-11-23T10:00:10+00:00',
      expires_at: futureExpiry,
      queue_ms: 2000,
      run_ms: 8000,
      total_ms: 10000,
      cost: { amount: '0.067000', currency: 'EUR' },
    };

    const rows = [
      primaryRow,
      {
        id: 'igr_01j5abcdefghjkmnpqrstvwxya',
        project_id: demoProject.id,
        model: 'flux/flux-2-max',
        provider: null,
        status: 'processing',
        created_at: '2026-11-23T08:00:00+00:00',
        submitted_at: '2026-11-23T08:00:01+00:00',
        completed_at: null,
        expires_at: pastExpiry,
        queue_ms: 1000,
        run_ms: null,
        total_ms: null,
        cost: { amount: '0.050000', currency: 'USD' },
      },
    ];

    await mockAuthApi(page, { requests: [], me: { status: 200, body: { data: demoUser } } });
    await mockManagementApi(page);

    await page.route(/\/api\/v1\/images\/models(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          data: [
            {
              model: 'google/nano-banana-2',
              providers: ['replicate'],
              price_classes: [
                {
                  key: 'resolution_1k',
                  label: '1K',
                  providers_count: 1,
                  average_price: { amount: '0.064833', currency: 'USD' },
                },
              ],
              model_settings: [],
            },
          ],
        }),
      });
    });

    await page.route(/\/api\/v1\/images\/generations(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          data: rows,
          meta: { next_cursor: null },
        }),
      });
    });

    await page.route(/\/api\/v1\/images\/history\/[^/?]+(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: primaryRow }),
      });
    });

    const statusRequests: string[] = [];
    await page.route(/\/api\/v1\/images\/generations\/[^/?]+(\?.*)?$/, async (route) => {
      statusRequests.push(route.request().url());
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          data: {
            id: primaryRow.id,
            status: 'succeeded',
            provider: 'replicate',
            initial_provider: 'replicate',
            routed: false,
            model: primaryRow.model,
            created_at: primaryRow.created_at,
            submitted_at: primaryRow.submitted_at,
            completed_at: primaryRow.completed_at,
            expires_at: futureExpiry,
            result: {
              prompt: 'Alpine peak',
              images: [{ mime_type: 'image/png', source_url: 'https://cdn.example/secret.png' }],
            },
            files: [
              {
                artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
                mime_type: 'image/png',
                size: 68,
                download_url:
                  '/api/v1/artifacts/download?generation=igr_1&artifact=art_1&signature=sig_1',
              },
            ],
          },
        }),
      });
    });

    await page.route(/\/api\/v1\/artifacts\/download(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'image/png',
        body: Buffer.from(png1x1Base64, 'base64'),
      });
    });

    await page.goto('/console/images/');
    await expect(page).toHaveTitle('Envai Teams');

    const faviconPath = '/console/brand/favicon.ico';
    await expect(page.locator('head link[rel="icon"]')).toHaveAttribute('href', faviconPath);
    const favicon = await request.get(faviconPath);
    expect(favicon.status()).toBe(200);

    await expect(page.getByRole('heading', { name: 'Immagini' })).toBeVisible();
    await expect(page.getByText(primaryRow.id)).toBeVisible();
    await expect(page.getByText('Scaduta senza esito')).toBeVisible();
    await expect(page.getByText('0.07 EUR')).toBeVisible();
    await expect(page.getByText('0.067000 USD')).toHaveCount(0);
    await expect(page.getByText('0.05 EUR')).toHaveCount(0);
    await expect(page.getByText('0.050000 USD')).toHaveCount(0);

    const openBtn = page.getByRole('button', { name: `Apri dettagli di ${primaryRow.id}` });
    await openBtn.click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('0.07 EUR')).toHaveCount(2);
    await expect(dialog.getByText('0.067000 USD')).toHaveCount(0);
    await expect(page.getByAltText(`Immagine generata 1 per ${primaryRow.id}`)).toBeVisible();
    expect(statusRequests.length).toBeGreaterThanOrEqual(1);
    for (const url of statusRequests) {
      expect(new URL(url).searchParams.get('require_encryption')).toBe('1');
    }

    await page.getByRole('tab', { name: 'JSON' }).click();
    await expect(page.locator('pre')).toContainText('Alpine peak');
    await expect(page.locator('pre')).not.toContainText('download_url');
    await expect(page.locator('pre')).not.toContainText('source_url');

    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(openBtn).toBeFocused();

    await page.getByRole('link', { name: 'Genera immagine', exact: true }).click();
    await expect(page).toHaveURL(/\/console\/images\/generate\//);
    await expect(page).toHaveTitle('Envai Teams');
    await expect(page.getByText('Invio reale disabilitato in questo ambiente')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Genera immagine' })).toBeDisabled();
    await expect(page.getByText('1K', { exact: true })).toBeVisible();
    await expect(page.getByText(/0\.064833/)).toHaveCount(0);
  });

  test('layout mobile senza overflow orizzontale su /console/images/', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await mockAuthApi(page, { requests: [], me: { status: 200, body: { data: demoUser } } });
    await mockManagementApi(page);
    await page.route(/\/api\/v1\/images\/models(\?.*)?$/, async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: '{"data":[]}' });
    });
    await page.route(/\/api\/v1\/images\/generations(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: '{"data":[],"meta":{"next_cursor":null}}',
      });
    });

    await page.goto('/console/images/');
    await expect(page.getByRole('heading', { name: 'Immagini' })).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    );
    expect(overflow).toBe(false);
  });

  test('collegamento modello da tabella e dettaglio verso /console/images/generate/ con preselezione, recupero e back/forward', async ({
    page,
  }) => {
    const futureExpiry = new Date(Date.now() + 60 * 60 * 1000).toISOString();
    const row = {
      id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
      project_id: demoProject.id,
      model: 'openai/gpt-image-1.5',
      provider: 'openai',
      status: 'succeeded',
      created_at: '2026-11-23T10:00:00+00:00',
      submitted_at: '2026-11-23T10:00:02+00:00',
      completed_at: '2026-11-23T10:00:10+00:00',
      expires_at: futureExpiry,
      queue_ms: 2000,
      run_ms: 8000,
      total_ms: 10000,
      cost: null,
    };

    const paidRequests: string[] = [];
    await mockAuthApi(page, { requests: [], me: { status: 200, body: { data: demoUser } } });
    await mockManagementApi(page);

    await page.route(/\/api\/v1\/images\/models(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          data: [
            {
              model: 'google/nano-banana-2',
              providers: ['replicate'],
              price_classes: [],
              model_settings: [],
            },
            {
              model: 'openai/gpt-image-1.5',
              providers: ['openai'],
              price_classes: [],
              model_settings: [],
            },
          ],
        }),
      });
    });

    await page.route(/\/api\/v1\/images\/generations(\?.*)?$/, async (route) => {
      if (route.request().method() === 'POST') {
        paidRequests.push(route.request().url());
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: [row], meta: { next_cursor: null } }),
      });
    });

    await page.route(/\/api\/v1\/images\/history\/[^/?]+(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: row }),
      });
    });

    await page.route(/\/api\/v1\/images\/generations\/[^/?]+(\?.*)?$/, async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          data: {
            id: row.id,
            status: 'succeeded',
            provider: 'openai',
            initial_provider: 'openai',
            routed: false,
            model: row.model,
            created_at: row.created_at,
            submitted_at: row.submitted_at,
            completed_at: row.completed_at,
            expires_at: futureExpiry,
          },
        }),
      });
    });

    await page.goto(
      `/console/images/?company=${demoCompany.id}&project=${demoProject.id}&status=succeeded&after=2026-11-01`,
    );

    const tableModelLink = page.getByRole('link', { name: /openai\/gpt-image-1\.5/ });
    await expect(tableModelLink).toHaveAttribute(
      'href',
      `/console/images/generate/?company=${demoCompany.id}&project=${demoProject.id}&model=openai%2Fgpt-image-1.5`,
    );

    await tableModelLink.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(
      new RegExp(
        `/console/images/generate/\\?company=${demoCompany.id}&project=${demoProject.id}&model=openai%2Fgpt-image-1\\.5`,
      ),
    );
    await expect(page.getByLabel('Modello')).toHaveValue('openai/gpt-image-1.5');
    await page.getByRole('tab', { name: 'JSON' }).click();
    await expect(page.getByLabel('Richiesta JSON canonica')).toContainText('openai/gpt-image-1.5');

    await page.goBack();
    await expect(page).toHaveURL(/\/console\/images\/\?/);
    await expect(page.getByRole('dialog')).toHaveCount(0);

    await page.getByRole('button', { name: `Apri dettagli di ${row.id}` }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    const detailModelLinks = dialog.getByRole('link', { name: /openai\/gpt-image-1\.5/ });
    await expect(detailModelLinks).toHaveCount(1);
    await detailModelLinks.first().click();

    await expect(page).toHaveURL(
      new RegExp(
        `/console/images/generate/\\?company=${demoCompany.id}&project=${demoProject.id}&model=openai%2Fgpt-image-1\\.5`,
      ),
    );
    await expect(page.getByLabel('Modello')).toHaveValue('openai/gpt-image-1.5');

    await page.goto(
      `/console/images/generate/?company=${demoCompany.id}&project=${demoProject.id}&model=google%2Fnano-banana-2`,
    );
    await expect(page.getByLabel('Modello')).toHaveValue('google/nano-banana-2');

    await page.goBack();
    await expect(page.getByLabel('Modello')).toHaveValue('openai/gpt-image-1.5');

    await page.goto(
      `/console/images/generate/?company=${demoCompany.id}&project=${demoProject.id}&model=unknown%2Fmissing`,
    );
    await expect(page.getByText(/Il modello «unknown\/missing» non è disponibile/)).toBeVisible();
    await expect(page.getByLabel('Modello')).toHaveValue('');
    await page.getByLabel('Modello').click();
    await page.getByRole('option', { name: 'google/nano-banana-2' }).click();
    await expect(page.getByLabel('Modello')).toHaveValue('google/nano-banana-2');
    await page.getByRole('tab', { name: 'JSON' }).click();
    await expect(page.getByLabel('Richiesta JSON canonica')).toContainText('google/nano-banana-2');

    expect(paidRequests).toHaveLength(0);
  });
});
