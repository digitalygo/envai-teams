import { expect, test, type Page, type Route } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  type LoggedRequest,
} from './support';

const workspaceId = 'wsp_01j5abcdefghjkmnpqrstvwxyz';
const initialContent = '<script>window.__filesystemExecuted = true</script>\n';

function descriptor(path: string, type: 'file' | 'directory', content?: string) {
  const name = path === '/' ? '' : (path.split('/').pop() ?? '');
  const mimeType = name.endsWith('.html')
    ? 'text/html'
    : name.endsWith('.txt') || name.endsWith('.md')
      ? 'text/plain'
      : name.endsWith('.pdf')
        ? 'application/pdf'
        : null;
  return {
    path: path === '/' ? '' : path.slice(1),
    name,
    type,
    size: content?.length ?? 0,
    modified_at: null,
    mime_type: type === 'directory' ? null : mimeType,
    ...(content === undefined ? {} : { content }),
  };
}

function response(route: Route, status: number, body: unknown) {
  return route.fulfill({
    status,
    contentType: 'application/json',
    body: status === 204 ? '' : JSON.stringify(body),
  });
}

function readBody(route: Route): Record<string, unknown> {
  const raw = route.request().postData();
  if (raw === null) {
    return {};
  }
  try {
    return JSON.parse(raw) as Record<string, unknown>;
  } catch {
    return {};
  }
}

async function setupWorkspaceApi(page: Page, requests: LoggedRequest[]) {
  const workspace = {
    id: workspaceId,
    name: 'Workspace demo',
    metadata: { description: 'File condivisi' },
    project_id: demoProject.id,
    created_by_user_id: demoUser.id,
    created_at: '2026-10-22T10:00:00Z',
    updated_at: '2026-10-22T10:00:00Z',
  };
  const files = new Map<string, string>([
    ['/guide.html', initialContent],
    ['/folder/note.txt', 'Nota di esempio\n'],
  ]);
  const directories = new Set(['/', '/wiki', '/skills', '/folder']);
  await mockAuthApi(page, { requests, user: demoUser });

  await page.route(/\/api\/v1\/workspaces(?:\/[^/?]+)?$/, async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (request.method() === 'GET' && path === '/api/v1/workspaces') {
      await response(route, 200, { data: [workspace] });
      return;
    }
    if (request.method() === 'GET' && path === `/api/v1/workspaces/${workspaceId}`) {
      await response(route, 200, { data: workspace });
      return;
    }
    await response(route, 404, { error: { type: 'not_found' } });
  });

  await page.route(
    /\/api\/v1\/workspaces\/[^/]+\/files(?:\/download)?(?:\?.*)?$/,
    async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      const isDownload = url.pathname.endsWith('/download');
      const path = url.searchParams.get('path') ?? '/';
      const rawBody = readBody(route);
      requests.push({
        method: request.method(),
        url: request.url(),
        headers: request.headers(),
        body: request.method() === 'GET' ? null : rawBody,
      });

      if (isDownload) {
        await response(route, 503, { error: { type: 'unavailable' } });
        return;
      }
      if (request.method() === 'GET') {
        if (directories.has(path)) {
          const prefix = path === '/' ? '/' : `${path}/`;
          const entries = new Map<string, ReturnType<typeof descriptor>>();
          for (const directoryPath of directories) {
            if (directoryPath === path || !directoryPath.startsWith(prefix)) {
              continue;
            }
            const name = directoryPath.slice(prefix.length);
            if (name !== '' && !name.includes('/')) {
              entries.set(name, descriptor(directoryPath, 'directory'));
            }
          }
          for (const filePath of files.keys()) {
            if (!filePath.startsWith(prefix)) {
              continue;
            }
            const name = filePath.slice(prefix.length);
            if (name !== '' && !name.includes('/')) {
              entries.set(name, descriptor(filePath, 'file'));
            }
          }
          await response(route, 200, {
            data: { ...descriptor(path, 'directory'), entries: [...entries.values()] },
          });
          return;
        }
        const content = files.get(path);
        if (content !== undefined) {
          await response(route, 200, { data: descriptor(path, 'file', content) });
          return;
        }
        if (path === '/archive.pdf') {
          await response(route, 200, { data: descriptor(path, 'file') });
          return;
        }
        await response(route, 404, { error: { type: 'not_found' } });
        return;
      }
      if (request.method() === 'POST') {
        const nextPath = String(rawBody.path);
        const content = String(rawBody.content);
        if (files.has(nextPath) || directories.has(nextPath)) {
          await response(route, 409, { error: { type: 'conflict' } });
          return;
        }
        files.set(nextPath, content);
        const segments = nextPath.split('/').filter(Boolean);
        let current = '';
        for (const segment of segments.slice(0, -1)) {
          current += `/${segment}`;
          directories.add(current);
        }
        await response(route, 201, { data: descriptor(nextPath, 'file') });
        return;
      }
      if (request.method() === 'PUT') {
        const nextPath = String(rawBody.path);
        const content = String(rawBody.content);
        if (!files.has(nextPath)) {
          await response(route, 404, { error: { type: 'not_found' } });
          return;
        }
        files.set(nextPath, content);
        await response(route, 200, { data: descriptor(nextPath, 'file', content) });
        return;
      }
      if (request.method() === 'DELETE') {
        const deletePath = String(rawBody.path);
        if (rawBody.recursive === true) {
          for (const filePath of files.keys()) {
            if (filePath.startsWith(`${deletePath}/`)) {
              files.delete(filePath);
            }
          }
          for (const directoryPath of directories) {
            if (directoryPath.startsWith(`${deletePath}/`)) {
              directories.delete(directoryPath);
            }
          }
          directories.delete(deletePath);
        } else {
          files.delete(deletePath);
        }
        await response(route, 204, null);
        return;
      }
      await response(route, 405, { error: { type: 'method_not_allowed' } });
    },
  );
}

function workspaceUrl(path: string) {
  const params = new URLSearchParams({
    company: demoCompany.id,
    project: demoProject.id,
    workspace: workspaceId,
    path,
  });
  return `/console/workspace/?${params.toString()}`;
}

test.describe('workspace files', () => {
  test('reads, edits, saves, and reloads HTML as text', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await setupWorkspaceApi(page, requests);
    await page.goto(workspaceUrl('/'));
    await page.getByRole('button', { name: /guide.html/ }).click();

    const editor = page.getByRole('textbox', { name: 'Contenuto del file' });
    await expect(editor).toHaveValue(initialContent);
    expect(
      await page.evaluate(
        () => (window as Window & { __filesystemExecuted?: boolean }).__filesystemExecuted,
      ),
    ).toBeUndefined();
    await editor.fill('<h1>Testo semplice</h1>');
    await page.getByRole('button', { name: 'Salva file' }).click();
    await expect(page.getByText('Nessuna modifica da salvare')).toBeVisible();
    await expect(page).not.toHaveURL(/Testo%20semplice/);

    await page.reload();
    await expect(page.getByRole('textbox', { name: 'Contenuto del file' })).toHaveValue(
      '<h1>Testo semplice</h1>',
    );
    const fileRequests = requests.filter((request) => request.url.includes('/files'));
    expect(fileRequests.length).toBeGreaterThan(2);
    expect(
      fileRequests.every((request) => request.headers['x-envai-project-id'] === demoProject.id),
    ).toBe(true);
    expect(fileRequests.some((request) => request.url.includes('content'))).toBe(false);
    const saveRequest = fileRequests.find((request) => request.method === 'PUT');
    expect(saveRequest?.body).toEqual({ path: '/guide.html', content: '<h1>Testo semplice</h1>' });
  });

  test('creates a nested skill and rejects an unsafe path without a request', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await setupWorkspaceApi(page, requests);
    await page.goto(workspaceUrl('/skills'));
    await page.getByRole('button', { name: 'Crea skill' }).click();
    await page.getByLabel('Nome della skill').fill('Review guide');
    const createSkill = page.getByRole('button', { name: 'Crea skill' }).last();
    await expect(createSkill).toBeDisabled();
    await page.getByLabel('Descrizione della skill').fill('Usala per la revisione.');
    await createSkill.click();
    await expect(page).toHaveURL(/path=%2Fskills%2Freview-guide%2FSKILL.md/);
    await expect(page.getByRole('textbox', { name: 'Contenuto del file' })).toHaveValue(
      '---\nname: "review-guide"\ndescription: "Usala per la revisione."\n---\n\n# Review guide\n',
    );

    const createRequest = requests.find((request) => request.method === 'POST');
    expect(createRequest?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(createRequest?.body).toEqual({
      path: '/skills/review-guide/SKILL.md',
      content:
        '---\nname: "review-guide"\ndescription: "Usala per la revisione."\n---\n\n# Review guide\n',
    });

    const invalidRequestCount = requests.filter((request) => request.url.includes('/files')).length;
    await page.goto(workspaceUrl('/../../secret.txt'));
    await expect(appAlert(page)).toContainText(
      'Il percorso non può contenere punti o segmenti relativi.',
    );
    expect(requests.filter((request) => request.url.includes('/files'))).toHaveLength(
      invalidRequestCount,
    );
  });

  test('confirms leaving a dirty draft and protects root and skills from deletion', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await setupWorkspaceApi(page, requests);
    await page.goto(workspaceUrl('/guide.html'));
    const editor = page.getByRole('textbox', { name: 'Contenuto del file' });
    await editor.fill(`${initialContent}bozza`);
    page.once('dialog', async (dialog) => dialog.dismiss());
    await page.getByRole('button', { name: 'Wiki' }).click();
    await expect(page).toHaveURL(/path=%2Fguide.html/);
    await expect(editor).toHaveValue(`${initialContent}bozza`);
    page.once('dialog', async (dialog) => dialog.accept());
    await page.getByRole('button', { name: 'Skill' }).click();
    await expect(page).toHaveURL(/path=%2Fskills/);
    await expect(page.getByRole('button', { name: 'Elimina cartella' })).toHaveCount(0);
    await page.getByRole('button', { name: '/' }).click();
    await expect(page).toHaveURL(/path=%2F$/);
    await expect(page.getByRole('button', { name: 'Elimina cartella' })).toHaveCount(0);
    expect(requests.some((request) => request.method === 'DELETE' && request.body !== null)).toBe(
      false,
    );
  });

  test('uses the download endpoint and reports unavailable binary storage', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await setupWorkspaceApi(page, requests);
    await page.goto(workspaceUrl('/archive.pdf'));
    await expect(page.getByText(/Questo formato non è disponibile nell'editor/)).toBeVisible();
    await page.getByRole('button', { name: 'Scarica file' }).click();
    await expect(appAlert(page)).toContainText(
      'I file binari potrebbero richiedere uno storage non configurato.',
    );

    const downloadRequest = requests.find((request) => request.url.includes('/files/download'));
    expect(downloadRequest?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(new URL(downloadRequest?.url ?? 'http://localhost').searchParams.get('path')).toBe(
      '/archive.pdf',
    );
  });
});
