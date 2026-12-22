import { expect, test } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  type LoggedRequest,
  type MockProject,
} from './support';

type ProjectSkillFixture = {
  id: string;
  project_id: string;
  created_by_user_id: string | null;
  name: string;
  description: string | null;
  content: string;
  created_at: string;
  updated_at: string;
};

const otherProject: MockProject = {
  ...demoProject,
  id: 'prj_01j6demoproject00000000b',
  name: 'Progetto Beta',
};

const existingSkill: ProjectSkillFixture = {
  id: 'skl_01j5demoguide00000000000a',
  project_id: demoProject.id,
  created_by_user_id: null,
  name: 'review-guide',
  description: 'Istruzioni condivise',
  content: '## Istruzioni\n\nConserva il Markdown.\n<script>alert("test")</script>\n',
  created_at: '2026-10-27T09:00:00.000000Z',
  updated_at: '2026-10-27T09:00:00.000000Z',
};

function recordRequest(request: import('@playwright/test').Request, requests: LoggedRequest[]) {
  requests.push({
    method: request.method(),
    url: request.url(),
    headers: request.headers(),
    body: request.postData() === null ? null : request.postDataJSON(),
  });
}

async function mockProjectSkillApi(
  page: import('@playwright/test').Page,
  requests: LoggedRequest[],
  initialSkills: ProjectSkillFixture[] = [existingSkill],
): Promise<void> {
  const skills = [...initialSkills];
  await page.route(/\/api\/v1\/projects\/[^/]+\/skills(?:\/[^/?]+)?$/, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    recordRequest(request, requests);
    const parts = /\/api\/v1\/projects\/([^/]+)\/skills(?:\/([^/]+))?$/.exec(url.pathname);
    const projectId = decodeURIComponent(parts?.[1] ?? '');
    const skillId = parts?.[2] === undefined ? null : decodeURIComponent(parts[2]);
    if (request.method() === 'GET' && skillId === null) {
      const data = skills.filter((skill) => skill.project_id === projectId);
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data }),
      });
      return;
    }
    if (request.method() === 'GET' && skillId !== null) {
      const skill = skills.find(
        (candidate) => candidate.id === skillId && candidate.project_id === projectId,
      );
      await route.fulfill(
        skill === undefined
          ? {
              status: 404,
              contentType: 'application/json',
              body: JSON.stringify({ error: { type: 'not_found', message: 'missing' } }),
            }
          : { status: 200, contentType: 'application/json', body: JSON.stringify({ data: skill }) },
      );
      return;
    }
    if (request.method() === 'POST' && skillId === null) {
      const body = request.postDataJSON() as Omit<
        ProjectSkillFixture,
        'id' | 'project_id' | 'created_by_user_id' | 'created_at' | 'updated_at'
      >;
      const created: ProjectSkillFixture = {
        id: 'skl_01j6demonewguide000000000b',
        project_id: projectId,
        created_by_user_id: demoUser.id,
        name: body.name,
        description: body.description,
        content: body.content,
        created_at: '2026-10-27T10:00:00.000000Z',
        updated_at: '2026-10-27T10:00:00.000000Z',
      };
      skills.push(created);
      await route.fulfill({
        status: 201,
        contentType: 'application/json',
        body: JSON.stringify({ data: created }),
      });
      return;
    }
    if (request.method() === 'PUT' && skillId !== null) {
      const index = skills.findIndex(
        (candidate) => candidate.id === skillId && candidate.project_id === projectId,
      );
      if (index === -1) {
        await route.fulfill({
          status: 404,
          contentType: 'application/json',
          body: JSON.stringify({ error: { type: 'not_found' } }),
        });
        return;
      }
      const current = skills[index];
      if (current === undefined) {
        await route.fulfill({
          status: 404,
          contentType: 'application/json',
          body: JSON.stringify({ error: { type: 'not_found' } }),
        });
        return;
      }
      const body = request.postDataJSON() as Partial<ProjectSkillFixture>;
      const updated: ProjectSkillFixture = {
        ...current,
        ...body,
        updated_at: '2026-10-27T10:01:00.000000Z',
      };
      skills[index] = updated;
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: updated }),
      });
      return;
    }
    if (request.method() === 'DELETE' && skillId !== null) {
      const index = skills.findIndex(
        (candidate) => candidate.id === skillId && candidate.project_id === projectId,
      );
      if (index === -1) {
        await route.fulfill({
          status: 404,
          contentType: 'application/json',
          body: JSON.stringify({ error: { type: 'not_found' } }),
        });
        return;
      }
      skills.splice(index, 1);
      await route.fulfill({ status: 204, contentType: 'application/json', body: '' });
      return;
    }
    await route.fulfill({
      status: 404,
      contentType: 'application/json',
      body: JSON.stringify({ error: { type: 'not_found' } }),
    });
  });
}

test.describe('project skill management', () => {
  test('creates, reads, updates, searches and deletes shared skills without paid requests', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests);

    await page.goto(`/console/skills/?company=${demoCompany.id}&project=${demoProject.id}`);
    await expect(page.getByRole('heading', { level: 1, name: 'Skill di progetto' })).toBeVisible();
    await expect(page.getByText('Sola lettura per gli agenti')).toBeVisible();
    await expect(
      page.getByText('Le skill di progetto sono disponibili in tutti i workspace e team.', {
        exact: false,
      }),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'Skill di progetto' })).toHaveAttribute(
      'href',
      `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}`,
    );

    await page.getByRole('searchbox', { name: 'Cerca una skill' }).fill('review-guide');
    await page.getByRole('link', { name: 'Apri la skill review-guide' }).click();
    await expect(
      page.getByRole('heading', { level: 1, name: 'Modifica skill di progetto' }),
    ).toBeVisible();
    const markdown = page.getByLabel('Contenuto Markdown');
    await expect(markdown).toHaveValue(existingSkill.content);
    await expect(page.getByRole('heading', { name: '## Istruzioni' })).toHaveCount(0);
    await expect(page.locator('script').filter({ hasText: 'alert("test")' })).toHaveCount(0);
    await expect(markdown).toBeEnabled();

    await page.getByRole('link', { name: 'Torna alle skill di progetto' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Skill di progetto' })).toBeVisible();
    await page.getByRole('button', { name: 'Crea skill', exact: true }).click();
    await expect(
      page.getByRole('heading', { level: 1, name: 'Nuova skill di progetto' }),
    ).toBeVisible();
    await page.getByLabel('Nome', { exact: true }).fill('field-manual');
    await page.getByLabel('Contenuto Markdown').fill('# Manuale\n\nTesto preservato.  \n');
    await page.getByLabel('Descrizione').fill('   ');
    await page.getByRole('button', { name: 'Crea skill', exact: true }).click();
    await expect(page.getByText('Inserisci una descrizione della skill.')).toBeVisible();
    await expect(page.getByLabel('Descrizione')).toBeFocused();
    expect(
      requests.some((request) => request.method === 'POST' && request.url.includes('/skills')),
    ).toBe(false);
    await page.getByLabel('Descrizione').fill('Guida condivisa');
    await page.getByRole('button', { name: 'Crea skill', exact: true }).click();
    await expect(page).toHaveURL((url) => !url.searchParams.has('skill'));
    await expect(page.getByRole('status').filter({ hasText: 'Skill creata' })).toBeVisible();
    await expect(page.getByRole('row').filter({ hasText: 'field-manual' })).toContainText('Novità');
    await page.getByRole('link', { name: 'field-manual', exact: true }).click();
    await expect(page.getByLabel('Nome', { exact: true })).toHaveValue('field-manual');

    await page.getByLabel('Contenuto Markdown').fill('## Aggiornato\n\nNuovo contenuto.\n');
    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect(page.getByLabel('Contenuto Markdown')).toHaveValue(
      '## Aggiornato\n\nNuovo contenuto.\n',
    );
    await page.getByRole('button', { name: 'Elimina', exact: true }).click();
    await page.getByRole('button', { name: 'Elimina skill' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Skill di progetto' })).toBeVisible();
    await expect(page.getByRole('status').filter({ hasText: 'Skill eliminata' })).toBeVisible();
    await expect(page.getByText('field-manual')).toHaveCount(0);

    const skillRequests = requests.filter((request) => request.url.includes('/skills'));
    expect(skillRequests.length).toBeGreaterThanOrEqual(5);
    for (const request of skillRequests) {
      expect(request.headers['x-envai-project-id']).toBe(demoProject.id);
      expect(request.headers.authorization).toBeUndefined();
    }
    const create = skillRequests.find((request) => request.method === 'POST');
    expect(create?.headers['x-csrf-token']).toBeTruthy();
    expect(create?.body).toEqual({
      name: 'field-manual',
      description: 'Guida condivisa',
      content: '# Manuale\n\nTesto preservato.  \n',
    });
    expect(create?.body).not.toHaveProperty('project_id');
    expect(create?.body).not.toHaveProperty('created_by_user_id');
    const update = skillRequests.find((request) => request.method === 'PUT');
    expect(update?.body).toEqual({ content: '## Aggiornato\n\nNuovo contenuto.\n' });
    expect(requests.some((request) => /\/atp\/v3|\/completions|\/chats/.test(request.url))).toBe(
      false,
    );
  });

  test('persists a new description on a legacy skill and only warns while the draft is unsaved', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    const legacy = { ...existingSkill, description: null };
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests, [legacy]);
    let failNextSave = true;
    const url = `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=${legacy.id}`;
    await page.route(/\/api\/v1\/projects\/[^/]+\/skills\/[^/?]+$/, async (route) => {
      if (route.request().method() === 'PUT' && failNextSave) {
        failNextSave = false;
        await route.fulfill({ status: 503, json: { error: { type: 'unavailable' } } });
        return;
      }
      await route.fallback();
    });

    await page.goto(url);
    const description = page.getByLabel('Descrizione');
    const value = 'Usala per verificare le modifiche a un documento.';
    await expect(description).toHaveValue('');
    await expect(description).toHaveAttribute('aria-required', 'true');
    await description.fill(value);
    const save = page.getByRole('button', { name: 'Salva modifiche' });
    const firstWrite = page.waitForResponse(
      (response) => response.request().method() === 'PUT' && response.url().endsWith(legacy.id),
    );
    await save.click();
    expect((await firstWrite).status()).toBe(503);
    await expect(save).toBeEnabled();
    await expect(description).toHaveValue(value);
    await expect(page.getByText('Modifiche salvate.')).toHaveCount(0);

    const warning = page.waitForEvent('dialog');
    const leave = page.getByRole('link', { name: 'Torna alle skill di progetto' }).click();
    const dialog = await warning;
    expect(dialog.message()).toContain('Le modifiche non salvate andranno perse');
    await dialog.dismiss();
    await leave;
    await expect(page).toHaveURL(url);

    const write = page.waitForResponse(
      (response) => response.request().method() === 'PUT' && response.url().endsWith(legacy.id),
    );
    await save.click();
    const saved = await write;
    expect(saved.status()).toBe(200);
    expect(saved.request().postDataJSON()).toEqual({ description: value });
    expect((await saved.json()).data.description).toBe(value);
    await expect(page.getByRole('status').filter({ hasText: 'Modifiche salvate.' })).toBeVisible();

    const unexpected: string[] = [];
    page.on('dialog', async (popup) => {
      unexpected.push(popup.message());
      await popup.accept();
    });
    await page.getByRole('link', { name: 'Torna alle skill di progetto' }).click();
    await expect(page.getByRole('heading', { name: 'Skill di progetto', level: 1 })).toBeVisible();
    expect(unexpected).toEqual([]);

    const reload = page.waitForResponse(
      (response) =>
        response.request().method() === 'GET' &&
        new URL(response.url()).pathname.endsWith(`/skills/${legacy.id}`),
    );
    await page.goto(url);
    const read = await reload;
    expect(read.status()).toBe(200);
    expect((await read.json()).data.description).toBe(value);
    await expect(description).toHaveValue(value);
  });

  test('blocks dirty project changes, preserves navigation scope, then loads the selected project', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      user: demoUser,
      management: { projects: [demoProject, otherProject] },
    });
    await mockProjectSkillApi(page, requests);

    await page.goto(
      `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=${existingSkill.id}`,
    );
    await expect(
      page.getByRole('heading', { level: 1, name: 'Modifica skill di progetto' }),
    ).toBeVisible();
    const content = page.getByLabel('Contenuto Markdown');
    await content.fill(`${existingSkill.content}Bozza locale`);

    page.once('dialog', async (dialog) => dialog.dismiss());
    await page.getByLabel('Progetto').selectOption(otherProject.id);
    await expect(page).toHaveURL(new RegExp(`project=${demoProject.id}`));
    await expect(content).toHaveValue(`${existingSkill.content}Bozza locale`);
    expect(requests.some((request) => request.url.includes(`/${otherProject.id}/skills`))).toBe(
      false,
    );

    page.once('dialog', async (dialog) => dialog.accept());
    await page.getByRole('link', { name: 'Torna alle skill di progetto' }).click();
    await expect(page).toHaveURL(
      new RegExp(`/console/skills/\\?company=${demoCompany.id}&project=${demoProject.id}$`),
    );
    await page.getByLabel('Progetto').selectOption(otherProject.id);
    await expect(page).toHaveURL(
      `/console/skills/?company=${demoCompany.id}&project=${otherProject.id}`,
    );
    await expect(page.getByText('Nessuna skill di progetto')).toBeVisible();
    const otherProjectList = requests.find(
      (request) => request.url.includes(`/${otherProject.id}/skills`) && request.method === 'GET',
    );
    expect(otherProjectList?.headers['x-envai-project-id']).toBe(otherProject.id);
  });

  test('returns a scoped 404 for a skill that is not in the selected project', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests);

    await page.goto(
      `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=skl_from_another_project`,
    );
    await expect(appAlert(page)).toContainText(
      'La risorsa richiesta non esiste o non è più disponibile.',
    );

    const detail = requests.find((request) => request.url.endsWith('/skl_from_another_project'));
    expect(detail?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(requests.some((request) => request.url.includes('/atp/v3'))).toBe(false);
  });
});

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 390, height: 640 },
  { width: 320, height: 568 },
]) {
  test(`shows a separate dismissible banner after saving at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests);
    await page.goto(
      `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=${existingSkill.id}`,
    );
    const heading = page.getByRole('heading', { name: 'Modifica skill di progetto' });
    await heading.evaluate((element) => element.scrollIntoView({ block: 'start' }));
    const bar = page.locator('[data-editor-action-bar]');
    const save = bar.getByRole('button', { name: 'Salva modifiche' });
    await expect(save).toBeInViewport({ ratio: 1 });
    const details = page.getByLabel('Descrizione');
    await details.fill('Test del salvataggio senza scroll');
    await save.click();
    const banner = page.locator('[data-save-outcome=success]');
    await expect(banner.getByRole('status')).toHaveText('Modifiche salvate.');
    await expect(banner).toBeInViewport({ ratio: 1 });
    await expect(bar.getByText('Modifiche salvate.')).toHaveCount(0);
    const top = await banner.boundingBox();
    const bottom = await bar.boundingBox();
    expect(top!.y).toBeGreaterThanOrEqual(69);
    expect(top!.y + top!.height).toBeLessThan(bottom!.y);
    await banner.getByRole('button', { name: 'Chiudi conferma' }).click();
    await expect(banner).toHaveCount(0);
    await expect(save).toBeFocused();
    await details.fill('Una seconda modifica confermata');
    await save.click();
    await expect(banner).toBeInViewport({ ratio: 1 });
    await expect(save).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      viewport.width,
    );
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const content = await page.getByLabel('Contenuto Markdown').boundingBox();
    const actions = await bar.boundingBox();
    expect(content!.y + content!.height).toBeLessThanOrEqual(actions!.y);
  });
}

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 320, height: 568 },
]) {
  test(`keeps bottom scroll when retrying skill creation after validation at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests);
    const writes = () => requests.filter((request) => request.method !== 'GET');
    const retry = Promise.withResolvers<void>();
    await page.route(`**/api/v1/projects/${demoProject.id}/skills`, async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      recordRequest(route.request(), requests);
      if (writes().length === 1) {
        return route.fulfill({
          status: 422,
          json: {
            error: {
              type: 'validation',
              details: { description: ['Rendi la descrizione più precisa.'] },
            },
          },
        });
      }
      await retry.promise;
      return route.fulfill({ status: 503, json: { error: { type: 'unavailable' } } });
    });
    const editor = `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=new`;
    await page.goto(editor);
    const name = page.getByLabel('Nome', { exact: true });
    const details = page.getByLabel('Descrizione');
    const content = page.getByLabel('Contenuto Markdown');
    const save = page.getByRole('button', { name: 'Crea skill', exact: true });
    const notice = page.locator('[data-save-outcome=error]');
    const draft = {
      name: 'field-manual',
      description: 'Guida condivisa',
      content: '# Manuale\n\nTesto da conservare.',
    };
    await name.fill(draft.name);
    await details.fill(draft.description);
    await content.fill(draft.content);
    await content.evaluate((element) => {
      element.style.height = '1100px';
    });
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(details).not.toBeInViewport();
    expect(writes()).toHaveLength(0);
    await save.click();
    await expect(details).toBeFocused();
    await expect(details).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByText('Rendi la descrizione più precisa.')).toBeVisible();
    await expect(page).toHaveURL(editor);
    draft.description = 'Un testo corretto da conservare';
    await details.fill(draft.description);
    await expect(notice).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(save).toBeInViewport({ ratio: 1 });
    const bottom = await page.evaluate(() => window.scrollY);
    expect(bottom).toBeGreaterThan(0);
    expect(writes()).toHaveLength(1);
    try {
      await save.click();
      await expect.poll(() => writes().length).toBe(2);
      await expect(notice).toHaveCount(0);
      expect(await page.evaluate(() => window.scrollY)).toBe(bottom);
    } finally {
      retry.resolve();
    }
    await expect(notice.getByRole('alert')).toContainText(
      'Il servizio non è temporaneamente disponibile',
    );
    await expect(notice).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => window.scrollY)).toBe(bottom);
    await expect(name).toHaveValue(draft.name);
    await expect(details).toHaveValue(draft.description);
    await expect(content).toHaveValue(draft.content);
    await notice.getByRole('button', { name: 'Chiudi avviso' }).press('Enter');
    await expect(notice).toHaveCount(0);
    await expect(save).toBeFocused();
    await expect(save).toBeInViewport({ ratio: 1 });
    await expect(page).toHaveURL(editor);
    expect(writes().map((request) => request.method)).toEqual(['POST', 'POST']);
    expect(writes()[1]?.body).toEqual(draft);
  });

  test(`focuses a distant invalid field, but keeps scroll on a service error at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockProjectSkillApi(page, requests);
    let response: 'validation' | 'unavailable' = 'validation';
    let updates = 0;
    await page.route(/\/api\/v1\/projects\/[^/]+\/skills\/[a-zA-Z0-9_]+$/, async (route) => {
      if (route.request().method() !== 'PUT') return route.fallback();
      updates += 1;
      if (response === 'validation') {
        return route.fulfill({
          status: 422,
          json: {
            error: {
              type: 'validation',
              details: { description: ['Rendi la descrizione più precisa.'] },
            },
          },
        });
      }
      return route.fulfill({ status: 503, json: { error: { type: 'unavailable' } } });
    });
    await page.goto(
      `/console/skills/?company=${demoCompany.id}&project=${demoProject.id}&skill=${existingSkill.id}`,
    );
    const name = page.getByLabel('Nome', { exact: true });
    const details = page.getByLabel('Descrizione');
    const content = page.getByLabel('Contenuto Markdown');
    await expect(name).toHaveValue(existingSkill.name);
    await content.fill(
      '# Nota da conservare\n\n' + Array.from({ length: 60 }, (_, i) => `Riga ${i + 1}`).join('\n'),
    );
    await content.evaluate((element) => {
      element.style.height = '1100px';
    });
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const footer = page.locator('[data-editor-action-bar]');
    const save = footer.getByRole('button', { name: 'Salva modifiche' });
    const notice = page.locator('[data-save-outcome=error]');
    await expect(details).not.toBeInViewport();
    await save.click();
    await expect(notice).toBeInViewport({ ratio: 1 });
    await expect(details).toBeFocused();
    await expect(details).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByText('Rendi la descrizione più precisa.')).toBeVisible();
    const [fieldBounds, noticeBounds, footerBounds] = await Promise.all([
      details.boundingBox(),
      notice.boundingBox(),
      footer.boundingBox(),
    ]);
    expect(fieldBounds!.y).toBeGreaterThanOrEqual(noticeBounds!.y + noticeBounds!.height);
    expect(fieldBounds!.y + fieldBounds!.height).toBeLessThanOrEqual(footerBounds!.y);
    await expect(content).toHaveValue(/Nota da conservare/);
    response = 'unavailable';
    await details.fill('Un testo corretto da conservare');
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(save).toBeInViewport({ ratio: 1 });
    const initialScroll = await page.evaluate(() => window.scrollY);
    await save.click();
    await expect(notice).toContainText('Il servizio non è temporaneamente disponibile');
    await expect(details).toHaveValue('Un testo corretto da conservare');
    await expect(content).toHaveValue(/Nota da conservare/);
    expect(await page.evaluate(() => window.scrollY)).toBeCloseTo(initialScroll, 0);
    await expect(notice).toBeInViewport({ ratio: 1 });
    await expect(notice.getByRole('alert')).toHaveCount(1);
    await notice.getByRole('button', { name: 'Chiudi avviso' }).press('Enter');
    await expect(notice).toHaveCount(0);
    await expect(save).toBeFocused();
    await expect(save).toBeInViewport({ ratio: 1 });
    expect(updates).toBe(2);
  });
}
