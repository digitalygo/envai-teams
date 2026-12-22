import { expect, test, type Page, type TestInfo } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoTeam,
  demoUser,
  demoWorkspace,
  mockAuthApi,
  syntheticE2eToken,
  type LoggedRequest,
} from './support';

const identifier = (prefix: string, value: number) =>
  `${prefix}_${String(value).padStart(26, '0')}`;
const chatId = identifier('cht', 1);
const turnId = identifier('cmpl', 1);
const secondTurnId = identifier('cmpl', 2);
const orchestrator = {
  instance_id: identifier('ag', 1),
  name: 'Orchestratore ricerca',
  role: 'orchestrator',
  parent_id: null,
  model: 'synthetic/model',
};
const researcher = {
  ...orchestrator,
  instance_id: identifier('ag', 2),
  name: 'Ricercatore',
  role: 'subagent',
  parent_id: orchestrator.instance_id,
};
const secondWorkspace = { ...demoWorkspace, id: 'wsp_second_synthetic', name: 'workspace-secondo' };
const secondProject = { ...demoProject, id: 'prj_second_synthetic', name: 'Progetto Secondo' };
const usage = { input_tokens: 12, output_tokens: 8, cost_usd: 0, duration_ms: 100 };
const terminal = { turn_id: turnId, usage, cost: 0, chat_usage: usage, chat_cost: 0 };
const capabilities = {
  protocol_version: 3,
  contract_version: 3,
  supported_contract_versions: [3],
  legacy_v2_mode: 'disabled',
  families: ['turn', 'agent'],
  event_types: ['turn.started', 'agent.text.delta', 'turn.completed'],
  tool_kinds: ['server', 'client', 'knowledge', 'code'],
  features: ['replay'],
};

type BrowserStream = {
  url: string;
  headers: Record<string, string>;
  credentials?: RequestCredentials;
  redirect?: RequestRedirect;
  referrerPolicy?: ReferrerPolicy;
  closed: boolean;
  controller: ReadableStreamDefaultController<Uint8Array>;
};
declare global {
  interface Window {
    __envaiSyntheticStreams: BrowserStream[];
  }
}
type WireEvent = {
  v: number;
  id: string;
  seq: number;
  ts: string;
  chat_id: string;
  turn_id: string | null;
  agent: typeof orchestrator | typeof researcher | null;
  type: string;
  data: Record<string, unknown>;
};

function event(
  seq: number,
  type: string,
  data: Record<string, unknown>,
  agent: WireEvent['agent'] = null,
  activeTurn: string | null = turnId,
): WireEvent {
  return {
    v: 3,
    id: identifier('evt', seq),
    seq,
    ts: '2026-10-24T06:30:00Z',
    chat_id: chatId,
    turn_id: activeTurn,
    agent,
    type,
    data,
  };
}

async function installSyntheticStream(page: Page) {
  await page.addInitScript(() => {
    const state = window;
    state.__envaiSyntheticStreams = [];
    const nativeFetch = window.fetch.bind(window);
    window.fetch = async (input, options) => {
      const url = new URL(input instanceof Request ? input.url : String(input), location.href);
      if (
        url.origin !== location.origin ||
        !/^\/api\/v1\/atp\/v3\/chats\/[^/]+\/events$/.test(url.pathname)
      ) {
        return nativeFetch(input, options);
      }
      const fixture: BrowserStream = {
        url: url.href,
        headers: Object.fromEntries(new Headers(options?.headers).entries()),
        credentials: options?.credentials,
        redirect: options?.redirect,
        referrerPolicy: options?.referrerPolicy,
        closed: false,
        controller: undefined as unknown as ReadableStreamDefaultController<Uint8Array>,
      };
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          fixture.controller = controller;
          options?.signal?.addEventListener(
            'abort',
            () => {
              if (!fixture.closed) {
                fixture.closed = true;
                controller.close();
              }
            },
            { once: true },
          );
        },
        cancel() {
          fixture.closed = true;
        },
      });
      state.__envaiSyntheticStreams.push(fixture);
      return new Response(body, {
        status: 200,
        headers: {
          'Content-Type': 'text/event-stream',
          'X-Envai-Contract-Version': '3',
        },
      });
    };
  });
}

async function emit(page: Page, events: WireEvent[], streamIndex = -1) {
  await page.evaluate(
    ({ frames, index }) => {
      const stream = window.__envaiSyntheticStreams.at(index);
      if (!stream || stream.closed) throw new Error('Synthetic stream is not open');
      const bytes = new TextEncoder().encode(frames);
      for (let offset = 0; offset < bytes.length; offset += 7) {
        stream.controller.enqueue(bytes.slice(offset, offset + 7));
      }
    },
    {
      frames: events.map((item) => `data: ${JSON.stringify(item)}\r\n\r\n`).join(''),
      index: streamIndex,
    },
  );
}

async function disconnect(page: Page) {
  await page.evaluate(() => {
    const stream = window.__envaiSyntheticStreams.at(-1);
    if (!stream || stream.closed) throw new Error('Synthetic stream is not open');
    stream.closed = true;
    stream.controller.close();
  });
}

async function streamCount(page: Page) {
  return page.evaluate(() => window.__envaiSyntheticStreams.length);
}

async function mockChatApi(page: Page) {
  const state = {
    requests: [] as LoggedRequest[],
    unexpected: [] as string[],
    capabilityStatus: 200,
    messageStatus: 202,
    messageBody: { status: 'accepted', turn_id: turnId } as Record<string, unknown>,
    messageDelay: 0,
    messageGate: null as Promise<void> | null,
    releaseMessageGate: null as (() => void) | null,
    cancelDelay: 0,
    acceptedTurnId: turnId,
    dictionaryStatus: 200,
    dictionaryBody: {
      chat_id: chatId,
      dictionary: {},
      dictionary_revision: 1,
    } as Record<string, unknown>,
  };
  await page.route('**/*', async (route) => {
    const url = new URL(route.request().url());
    if (['127.0.0.1', 'localhost'].includes(url.hostname) && !url.pathname.startsWith('/api/')) {
      await route.continue();
      return;
    }
    state.unexpected.push(url.href);
    await route.abort('blockedbyclient');
  });
  await mockAuthApi(page, {
    requests: state.requests,
    user: demoUser,
    management: { projects: [demoProject, secondProject] },
  });
  await installSyntheticStream(page);
  await page.route(/\/api\/v1\/teams\/[^/?]+(?:\?.*)?$/, async (route) => {
    await route.fulfill({
      json: {
        data: { ...demoTeam, project_id: route.request().headers()['x-envai-project-id'] },
      },
    });
  });
  await page.route(/\/api\/v1\/workspaces(?:\?.*)?$/, async (route) => {
    await route.fulfill({ json: { data: [demoWorkspace, secondWorkspace] } });
  });
  await page.route(/\/api\/v1\/workspaces\/[^/]+\/chats$/, async (route) => {
    const request = route.request();
    state.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: request.postDataJSON(),
    });
    await route.fulfill({
      status: 201,
      json: {
        data: {
          id: chatId,
          workspace_id: new URL(request.url()).pathname.split('/').at(-2),
          project_id: request.headers()['x-envai-project-id'],
          team_id: demoTeam.id,
          title: null,
          created_at: '2026-10-24T06:30:00Z',
          updated_at: '2026-10-24T06:30:00Z',
        },
      },
    });
  });
  await page.route('**/api/v1/atp/v3/**', async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    state.requests.push({
      method: request.method(),
      url: request.url(),
      headers: request.headers(),
      body: request.postDataJSON(),
    });
    const headers = { 'X-Envai-Contract-Version': '3' };
    if (pathname.endsWith('/capabilities')) {
      await route.fulfill({ status: state.capabilityStatus, headers, json: capabilities });
    } else if (pathname.endsWith('/messages')) {
      if (state.messageGate) await state.messageGate;
      if (state.messageDelay)
        await new Promise((resolve) => setTimeout(resolve, state.messageDelay));
      await route.fulfill({
        status: state.messageStatus,
        headers,
        json: state.messageBody,
      });
    } else if (pathname.endsWith('/cancel')) {
      if (state.cancelDelay) await new Promise((resolve) => setTimeout(resolve, state.cancelDelay));
      await route.fulfill({ status: 202, headers, json: { turn_id: state.acceptedTurnId } });
    } else if (pathname.endsWith('/dictionary')) {
      await route.fulfill({ status: state.dictionaryStatus, headers, json: state.dictionaryBody });
    } else {
      state.unexpected.push(request.url());
      await route.abort('blockedbyclient');
    }
  });
  return state;
}

type ChatMock = Awaited<ReturnType<typeof mockChatApi>>;

function requestsEnding(mock: ChatMock, suffix: string) {
  return mock.requests.filter((request) => new URL(request.url).pathname.endsWith(suffix));
}

function deletions(mock: ChatMock) {
  return mock.requests.filter((request) => request.method === 'DELETE');
}

async function openChat(page: Page) {
  await page.goto(
    `/console/team/test/?company=${demoCompany.id}&project=${demoProject.id}&team_id=${demoTeam.id}`,
  );
  await expect(page.getByRole('heading', { level: 1, name: 'Chat di test' })).toBeVisible();
  await page
    .getByRole('combobox', { name: 'Workspace', exact: true })
    .selectOption(demoWorkspace.id);
}

async function connect(page: Page) {
  await page.getByRole('button', { name: 'Apri chat di test', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Connesso · pronto' })).toBeVisible();
}

async function screenshot(page: Page, testInfo: TestInfo, name: string) {
  const path = testInfo.outputPath(`${name}.png`);
  await page.screenshot({ path, fullPage: true });
  await testInfo.attach(name, { path, contentType: 'image/png' });
}

async function beginTurn(page: Page, input = 'Prepara una ricerca sintetica') {
  await emit(page, [
    event(1, 'turn.started', { turn_id: turnId, input }),
    event(
      2,
      'agent.started',
      {
        name: orchestrator.name,
        role: orchestrator.role,
        model: orchestrator.model,
        parent_id: null,
      },
      orchestrator,
    ),
  ]);
}

test.describe('internal team test chat', () => {
  test('requires an explicit workspace and mints one temporary 1h credential per open without automatically sending a turn', async ({
    page,
  }, testInfo) => {
    const mock = await mockChatApi(page);
    await page.goto(
      `/console/team/test/?company=${demoCompany.id}&project=${demoProject.id}&team_id=${demoTeam.id}`,
    );
    const workspace = page.getByRole('combobox', { name: 'Workspace', exact: true });
    await expect(workspace).toHaveValue('');
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Apri chat di test', exact: true })).toHaveCount(
      0,
    );
    expect(requestsEnding(mock, '/capabilities')).toHaveLength(0);
    expect(requestsEnding(mock, '/api-keys')).toHaveLength(0);
    await workspace.selectOption(demoWorkspace.id);
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(requestsEnding(mock, '/api-keys')).toHaveLength(0);
    const open = page.getByRole('button', { name: 'Apri chat di test', exact: true });
    await open.focus();
    await expect(open).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('region', { name: 'Conversazione con il team' })).toBeVisible();
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(requestsEnding(mock, '/messages')).toHaveLength(0);
    expect(requestsEnding(mock, '/chats')).toHaveLength(1);
    expect(requestsEnding(mock, '/chats')[0]?.body).toEqual({ team_id: demoTeam.id });
    expect(requestsEnding(mock, '/chats')[0]?.headers.authorization).toBeUndefined();
    expect(requestsEnding(mock, '/capabilities')[0]?.headers.authorization).toBe(
      `Bearer ${syntheticE2eToken}`,
    );
    const creation = mock.requests.filter(
      (request) => request.method === 'POST' && new URL(request.url).pathname.endsWith('/api-keys'),
    );
    expect(creation).toHaveLength(1);
    expect(creation[0]?.body).toEqual({
      name: expect.stringContaining('Chat di test'),
      expires_at: '1h',
    });
    expect(creation[0]?.headers['x-csrf-token']).toBe('csrf-e2e-1');
    expect(creation[0]?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(creation[0]?.headers.authorization).toBeUndefined();
    const stream = await page.evaluate(() => {
      const { headers, credentials, redirect, referrerPolicy } = window.__envaiSyntheticStreams[0]!;
      return { headers, credentials, redirect, referrerPolicy };
    });
    expect(stream).toMatchObject({
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      headers: { 'x-envai-project-id': demoProject.id, 'x-envai-contract-version': '3' },
    });
    const persistentState = await page.evaluate(() =>
      JSON.stringify({
        local: { ...localStorage },
        session: { ...sessionStorage },
        cookie: document.cookie,
        url: location.href,
        html: document.documentElement.outerHTML,
      }),
    );
    expect(persistentState).not.toContain(syntheticE2eToken);
    expect(mock.unexpected).toEqual([]);
    await screenshot(page, testInfo, 'desktop-connected-empty');
  });

  test('renders incremental Markdown and collapsible activity without exposing internal payloads or loading external media', async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width: 1440, height: 1000 });
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    await page
      .getByLabel('Messaggio al team', { exact: true })
      .fill('Prepara una ricerca sintetica');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
    await beginTurn(page);
    await emit(page, [
      event(
        3,
        'agent.started',
        {
          name: researcher.name,
          role: researcher.role,
          model: researcher.model,
          parent_id: researcher.parent_id,
        },
        researcher,
      ),
      event(
        4,
        'agent.tool.start',
        {
          call_id: 'synthetic-tool',
          tool_name: 'Cerca fonti',
          kind: 'knowledge',
          args: { private: 'TOOL_ARGUMENT_MUST_NOT_RENDER' },
        },
        researcher,
      ),
      event(5, 'agent.reasoning.delta', { delta: 'REASONING_MUST_NOT_RENDER' }, orchestrator),
      event(6, 'agent.text.delta', { delta: 'SUBAGENT_TEXT_MUST_NOT_RENDER' }, researcher),
    ]);
    const activity = page.getByRole('button', { name: 'Attività · 2', exact: true });
    await expect(activity).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByText('Ricercatore', { exact: true })).toBeVisible();
    await expect(page.getByText('Cerca fonti', { exact: true })).toBeVisible();
    await screenshot(page, testInfo, 'desktop-streaming-activity');
    await emit(page, [
      event(7, 'agent.text.delta', { delta: '## Sintesi\n\nUna risposta **in' }, orchestrator),
    ]);
    await expect(page.getByRole('heading', { name: 'Sintesi', exact: true })).toBeVisible();
    await expect(activity).toHaveAttribute('aria-expanded', 'false');
    await emit(page, [
      event(
        8,
        'agent.text.delta',
        {
          delta:
            'crementale** con qualità.\n\n- Primo punto\n- Secondo punto\n\n[Documentazione](https://example.com/docs)\n\n![traccia](https://tracker.invalid/pixel.png)\n\n<script>window.bad = true</script>\n\n[pericoloso](javascript:alert(1))',
        },
        orchestrator,
      ),
    ]);
    const response = page.getByRole('article', { name: `Risposta di ${demoTeam.name}` });
    await expect(response.locator('[data-streamdown="strong"]')).toHaveText('incrementale');
    await expect(response).toContainText('qualità');
    const link = response.getByRole('link', { name: 'Documentazione', exact: true });
    await expect(link).toHaveAttribute('target', '_blank');
    await expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    await expect(link).toHaveAttribute('referrerpolicy', 'no-referrer');
    await expect(response.locator('img, iframe, script, video, audio')).toHaveCount(0);
    await expect(response.locator('a[href^="javascript:"]')).toHaveCount(0);
    await activity.focus();
    await page.keyboard.press('Enter');
    await expect(activity).toHaveAttribute('aria-expanded', 'true');
    await expect(activity).toBeFocused();
    await emit(page, [
      event(
        9,
        'agent.tool.complete',
        {
          call_id: 'synthetic-tool',
          result: { private: 'TOOL_RESULT_MUST_NOT_RENDER' },
          is_error: false,
          usage,
        },
        researcher,
      ),
      event(
        10,
        'agent.done',
        {
          status: 'completed',
          summary: 'INTERNAL_SUMMARY_MUST_NOT_RENDER',
          usage,
          duration_ms: 100,
        },
        researcher,
      ),
      event(11, 'turn.completed', { ...terminal, finish_reason: 'stop' }),
    ]);
    await expect(response.getByText('Risposta completata', { exact: true })).toBeVisible();
    await expect(page.locator('body')).not.toContainText('MUST_NOT_RENDER');
    expect(mock.unexpected).toEqual([]);
    await screenshot(page, testInfo, 'desktop-completed-markdown');
  });

  test('deduplicates rapid keyboard submissions and cancellation, retaining newer draft text and waiting for the terminal event', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    mock.messageDelay = 250;
    mock.cancelDelay = 250;
    await openChat(page);
    await connect(page);
    const composer = page.getByLabel('Messaggio al team', { exact: true });
    await composer.fill('Prima riga');
    await composer.press('Shift+Enter');
    await composer.press('End');
    await composer.press('a');
    await expect(composer).toHaveValue('Prima riga\na');
    await composer.press('Enter');
    await composer.press('Enter');
    await composer.fill('Una bozza successiva');
    await expect.poll(() => requestsEnding(mock, '/messages').length).toBe(1);
    await expect(page.getByRole('button', { name: 'Interrompi', exact: true })).toBeEnabled();
    await expect(composer).toHaveValue('Una bozza successiva');
    await expect(composer).toBeFocused();
    await beginTurn(page, 'Prima riga\na');
    const stop = page.getByRole('button', { name: 'Interrompi', exact: true });
    await stop.dblclick();
    await expect.poll(() => requestsEnding(mock, '/cancel').length).toBe(1);
    await expect(stop).toBeDisabled();
    await expect(page.getByRole('status').filter({ hasText: 'attendo conferma' })).toBeVisible();
    await composer.press('Enter');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    await emit(page, [event(3, 'turn.cancelled', { ...terminal, reason: 'user_request' })]);
    await expect(page.getByText('Interrotto', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Invia messaggio', exact: true })).toBeEnabled();
    mock.acceptedTurnId = secondTurnId;
    await composer.press('Enter');
    await expect.poll(() => requestsEnding(mock, '/messages').length).toBe(2);
    expect(requestsEnding(mock, '/messages').map((request) => request.body)).toEqual([
      { message: 'Prima riga\na' },
      { message: 'Una bozza successiva' },
    ]);
    expect(mock.unexpected).toEqual([]);
  });

  test('reconnects explicitly from the last cursor and ignores duplicate replay without resubmitting a message', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    await page
      .getByLabel('Messaggio al team', { exact: true })
      .fill('Continua dopo la disconnessione');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
    await beginTurn(page, 'Continua dopo la disconnessione');
    const partial = event(3, 'agent.text.delta', { delta: 'Risposta parziale. ' }, orchestrator);
    await emit(page, [partial]);
    await disconnect(page);
    const reconnect = page.getByRole('button', { name: 'Ricollega lo stream', exact: true });
    await expect(reconnect).toBeVisible();
    await reconnect.dblclick();
    await expect.poll(() => streamCount(page)).toBe(2);
    expect(
      await page.evaluate(() =>
        new URL(window.__envaiSyntheticStreams.at(-1)!.url).searchParams.get('after'),
      ),
    ).toBe('3');
    await emit(page, [
      partial,
      event(4, 'agent.text.delta', { delta: 'Connessione ripresa.' }, orchestrator),
      event(5, 'turn.completed', { ...terminal, finish_reason: 'stop' }),
    ]);
    const response = page.getByRole('article', { name: `Risposta di ${demoTeam.name}` });
    await expect(response).toContainText('Risposta parziale. Connessione ripresa.');
    expect((await response.innerText()).match(/Risposta parziale\./g)).toHaveLength(1);
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    expect(requestsEnding(mock, '/chats')).toHaveLength(1);
    expect(requestsEnding(mock, '/capabilities')).toHaveLength(2);
    expect(mock.unexpected).toEqual([]);
  });

  test('shows one billing refusal banner for the real user flow, keeps the draft and never resends automatically', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    mock.messageStatus = 402;
    mock.messageBody = {
      error: {
        type: 'billing_error',
        code: 'billing_wallet_insufficient',
        details: {
          notice: {
            id: identifier('evt', 90),
            type: 'billing.credit_exhausted',
            reason: 'credit_exhausted',
            scope: 'company',
            currency: 'EUR',
          },
        },
      },
    };
    await openChat(page);
    await connect(page);
    const composer = page.getByLabel('Messaggio al team', { exact: true });
    await composer.fill('Bozza rifiutata per credito');
    await composer.press('Enter');
    const banner = page.getByTestId('billing-notice');
    await expect(banner).toBeVisible();
    await expect(banner).toContainText('Credito aziendale esaurito');
    await expect(banner).toContainText('non viene ritrasmesso automaticamente');
    await expect(composer).toHaveValue('Bozza rifiutata per credito');
    await expect(composer).toBeEnabled();
    await expect(page.getByRole('status').filter({ hasText: 'Connesso · pronto' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Invia messaggio', exact: true })).toBeEnabled();
    await expect(page.locator('body')).not.toContainText('billing_wallet_insufficient');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    await emit(page, [
      {
        ...event(
          1,
          'billing.credit_exhausted',
          { reason: 'credit_exhausted', scope: 'company', currency: 'EUR' },
          null,
          null,
        ),
        id: identifier('evt', 90),
      },
    ]);
    await expect(page.getByTestId('billing-notice')).toHaveCount(1);
    await expect(page.getByTestId('billing-notice')).toContainText('Credito aziendale esaurito');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    const workspace = page.getByRole('combobox', { name: 'Workspace', exact: true });
    page.once('dialog', (dialog) => dialog.dismiss());
    await workspace.selectOption(secondWorkspace.id);
    await expect(workspace).toHaveValue(demoWorkspace.id);
    await expect(page.getByTestId('billing-notice')).toHaveCount(1);
    await expect(composer).toHaveValue('Bozza rifiutata per credito');
    page.once('dialog', (dialog) => dialog.accept());
    await workspace.selectOption(secondWorkspace.id);
    await expect(page.getByTestId('billing-notice')).toHaveCount(0);
    await expect(
      page.getByRole('button', { name: 'Apri chat di test', exact: true }),
    ).toBeVisible();
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    expect(mock.unexpected).toEqual([]);
  });

  test('keeps the banner and stop available when company credit ends mid-turn, at 320px too', async ({
    page,
  }, testInfo) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    const composer = page.getByLabel('Messaggio al team', { exact: true });
    await composer.fill('Lavoro fino all esaurimento');
    await composer.press('Enter');
    await beginTurn(page, 'Lavoro fino all esaurimento');
    await emit(page, [
      event(
        3,
        'billing.credit_exhausted',
        { reason: 'credit_exhausted', scope: 'company', currency: 'EUR' },
        null,
        turnId,
      ),
    ]);
    const banner = page.getByTestId('billing-notice');
    await expect(banner).toBeVisible();
    const stop = page.getByRole('button', { name: 'Interrompi', exact: true });
    await expect(stop).toBeEnabled();
    await stop.focus();
    await page.keyboard.press('Enter');
    await expect.poll(() => requestsEnding(mock, '/cancel').length).toBe(1);
    await emit(page, [event(4, 'turn.cancelled', { ...terminal, reason: 'user_request' })]);
    await expect(page.getByText('Interrotto', { exact: true })).toBeVisible();
    await expect(banner).toBeVisible();
    const send = page.getByRole('button', { name: 'Invia messaggio', exact: true });
    await expect(composer).toBeVisible();
    await expect(page.getByRole('status').filter({ hasText: 'Connesso · pronto' })).toBeVisible();
    await expect(send).toBeDisabled();
    await composer.fill('Nuova bozza dopo l interruzione');
    await expect(send).toBeEnabled();
    await page.setViewportSize({ width: 320, height: 720 });
    const box = await banner.boundingBox();
    expect(box?.width ?? Number.POSITIVE_INFINITY).toBeLessThanOrEqual(320);
    await screenshot(page, testInfo, 'billing-banner-320px');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    expect(mock.unexpected).toEqual([]);
  });

  test('confirms scope changes and removes the credential, draft and stream across workspaces and projects', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    await page.getByLabel('Messaggio al team', { exact: true }).fill('Bozza privata');
    const workspace = page.getByRole('combobox', { name: 'Workspace', exact: true });
    page.once('dialog', (dialog) => dialog.dismiss());
    await workspace.selectOption(secondWorkspace.id);
    await expect(workspace).toHaveValue(demoWorkspace.id);
    await expect(page.getByLabel('Messaggio al team', { exact: true })).toHaveValue(
      'Bozza privata',
    );
    page.once('dialog', (dialog) => dialog.accept());
    await workspace.selectOption(secondWorkspace.id);
    await expect(
      page.getByRole('button', { name: 'Apri chat di test', exact: true }),
    ).toBeVisible();
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Conversazione con il team' })).toHaveCount(0);
    expect(await page.evaluate(() => window.__envaiSyntheticStreams[0]?.closed)).toBe(true);
    expect(requestsEnding(mock, '/capabilities')).toHaveLength(1);
    await connect(page);
    await page.getByLabel('Messaggio al team', { exact: true }).fill('Seconda bozza privata');
    page.once('dialog', (dialog) => dialog.accept());
    await page
      .getByRole('banner')
      .getByRole('combobox', { name: 'Progetto', exact: true })
      .selectOption(secondProject.id);
    await expect(page).toHaveURL(new RegExp(`project=${secondProject.id}`));
    await expect(page.getByRole('region', { name: 'Conversazione con il team' })).toHaveCount(0);
    expect(
      await page.evaluate(() => window.__envaiSyntheticStreams.every((stream) => stream.closed)),
    ).toBe(true);
    expect(requestsEnding(mock, '/capabilities')).toHaveLength(2);
    expect(requestsEnding(mock, '/messages')).toHaveLength(0);
    const persisted = await page.evaluate(() =>
      JSON.stringify({
        local: { ...localStorage },
        session: { ...sessionStorage },
        html: document.documentElement.outerHTML,
      }),
    );
    expect(persisted).not.toContain(syntheticE2eToken);
    expect(persisted).not.toContain('Seconda bozza privata');
    expect(mock.unexpected).toEqual([]);
  });

  test('keeps failed authentication and uncertain submissions safe instead of silently replaying a paid turn', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    mock.capabilityStatus = 403;
    await openChat(page);
    await page.getByRole('button', { name: 'Apri chat di test', exact: true }).click();
    await expect(appAlert(page)).toContainText('non autorizzano questo progetto');
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(requestsEnding(mock, '/chats')).toHaveLength(0);
    await expect.poll(() => deletions(mock).length).toBe(1);
    mock.capabilityStatus = 200;
    await connect(page);
    mock.messageStatus = 503;
    const composer = page.getByLabel('Messaggio al team', { exact: true });
    await composer.fill('Messaggio con esito incerto');
    await composer.press('Enter');
    await expect(appAlert(page)).toContainText('Non inviarla di nuovo');
    await composer.press('Enter');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    await expect(composer).toHaveValue('Messaggio con esito incerto');
    await expect(page.getByRole('button', { name: 'Interrompi', exact: true })).toBeVisible();
    expect(mock.unexpected).toEqual([]);
  });

  test('mints exactly one temporary 1h credential for a rapid double activation', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    const open = page.getByRole('button', { name: 'Apri chat di test', exact: true });
    await open.dblclick();
    await expect(page.getByRole('status').filter({ hasText: 'Connesso · pronto' })).toBeVisible();
    expect(requestsEnding(mock, '/api-keys')).toHaveLength(1);
    expect(requestsEnding(mock, '/chats')).toHaveLength(1);
    expect(requestsEnding(mock, '/messages')).toHaveLength(0);
    expect(mock.unexpected).toEqual([]);
  });

  test('revokes only its own temporary key when closing an idle chat', async ({ page }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    await page.getByRole('button', { name: 'Chiudi chat', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Chiudere questa chat di test?' });
    await dialog.getByRole('button', { name: 'Chiudi la chat di test', exact: true }).click();
    await expect.poll(() => deletions(mock).length).toBe(1);
    expect(deletions(mock)[0]?.url).toContain('key_01j5demoapikey00000000new');
    expect(deletions(mock)[0]?.headers['x-envai-project-id']).toBe(demoProject.id);
    expect(requestsEnding(mock, '/cancel')).toHaveLength(0);
    expect(
      mock.requests.filter(
        (request) =>
          request.method === 'GET' && new URL(request.url).pathname.endsWith('/api-keys'),
      ),
    ).toHaveLength(0);
    await expect(
      page.getByRole('button', { name: 'Apri chat di test', exact: true }),
    ).toBeVisible();
    expect(mock.unexpected).toEqual([]);
  });

  test('keeps server work running and clears the local credential when closing during an active turn', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    await page.getByLabel('Messaggio al team', { exact: true }).fill('Lavoro in corso');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
    await beginTurn(page, 'Lavoro in corso');
    await page.getByRole('button', { name: 'Chiudi chat', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Chiudere questa chat di test?' });
    await dialog.getByRole('button', { name: 'Chiudi la chat di test', exact: true }).click();
    await expect(
      page.getByRole('button', { name: 'Apri chat di test', exact: true }),
    ).toBeVisible();
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(deletions(mock)).toHaveLength(0);
    expect(requestsEnding(mock, '/cancel')).toHaveLength(0);
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    const persisted = await page.evaluate(() =>
      JSON.stringify({
        local: { ...localStorage },
        session: { ...sessionStorage },
        html: document.documentElement.outerHTML,
      }),
    );
    expect(persisted).not.toContain(syntheticE2eToken);
    expect(mock.unexpected).toEqual([]);
  });

  test('reports an expired automatic key and reopens with a new one instead of asking for a paste', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await openChat(page);
    await connect(page);
    mock.messageStatus = 401;
    const composer = page.getByLabel('Messaggio al team', { exact: true });
    await composer.fill('Messaggio protetto');
    await composer.press('Enter');
    await expect(appAlert(page)).toContainText('automaticamente');
    await expect(page.locator('input[type="password"]')).toHaveCount(0);
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    await composer.press('Enter');
    expect(requestsEnding(mock, '/messages')).toHaveLength(1);
    expect(requestsEnding(mock, '/api-keys')).toHaveLength(1);
    await expect.poll(() => deletions(mock).length).toBe(1);
    await page.getByRole('button', { name: 'Chiudi chat', exact: true }).click();
    await page
      .getByRole('dialog', { name: 'Chiudere questa chat di test?' })
      .getByRole('button', { name: 'Chiudi la chat di test', exact: true })
      .click();
    await connect(page);
    expect(requestsEnding(mock, '/api-keys')).toHaveLength(2);
    expect(deletions(mock)).toHaveLength(1);
    expect(mock.unexpected).toEqual([]);
  });

  for (const viewport of [
    { width: 320, height: 740 },
    { width: 390, height: 844 },
  ]) {
    test(`keeps mobile chat controls and long Markdown within ${viewport.width}px`, async ({
      page,
    }, testInfo) => {
      await page.setViewportSize(viewport);
      const mock = await mockChatApi(page);
      await openChat(page);
      await screenshot(page, testInfo, `mobile-${viewport.width}-credential`);
      await connect(page);
      await page.getByLabel('Messaggio al team', { exact: true }).fill('Controlla la resa mobile');
      await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
      await beginTurn(page, 'Controlla la resa mobile');
      await emit(page, [
        event(
          3,
          'agent.text.delta',
          {
            delta: `## Risultato mobile\n\nUna risposta leggibile sul telefono.\n\n\`\`\`text\n${'lungo'.repeat(80)}\n\`\`\`\n\n| Colonna uno | Colonna due |\n| --- | --- |\n| ${'contenuto'.repeat(20)} | prova |`,
          },
          orchestrator,
        ),
        event(4, 'turn.completed', { ...terminal, finish_reason: 'stop' }),
      ]);
      await expect(page.getByText('Risposta completata', { exact: true })).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        viewport.width,
      );
      const composer = page.getByLabel('Messaggio al team', { exact: true });
      await composer.fill('Un altro messaggio');
      await composer.scrollIntoViewIfNeeded();
      const send = page.getByRole('button', { name: 'Invia messaggio', exact: true });
      const sendBox = await send.boundingBox();
      expect(sendBox?.height ?? 0).toBeGreaterThanOrEqual(44);
      expect((sendBox?.x ?? 0) + (sendBox?.width ?? 0)).toBeLessThanOrEqual(viewport.width);
      await composer.focus();
      await page.keyboard.press('Tab');
      await expect(send).toBeFocused();
      expect(mock.unexpected).toEqual([]);
      await screenshot(page, testInfo, `mobile-${viewport.width}-conversation`);
    });
  }

  test('supports opt-in PII anonymization without rendering raw originals or dictionary deltas', async ({
    page,
  }) => {
    const piiCapabilities = {
      ...capabilities,
      features: [...capabilities.features, 'pii_anonymization'],
      event_types: [...capabilities.event_types, 'turn.dictionary.delta'],
    };
    const mock = await mockChatApi(page);
    await page.route('**/api/v1/atp/v3/capabilities', async (route) => {
      await route.fulfill({
        status: 200,
        headers: {
          'Content-Type': 'application/json',
          'X-Envai-Contract-Version': '3',
        },
        body: JSON.stringify(piiCapabilities),
      });
    });
    await page.route('**/api/v1/atp/v3/chats/*/messages', async (route) => {
      const body = JSON.parse(route.request().postData() ?? '{}') as {
        message?: string;
        anonymize?: boolean;
      };
      const currentTurn = body.message?.includes('fail') ? secondTurnId : turnId;
      await route.fulfill({
        status: 202,
        headers: {
          'Content-Type': 'application/json',
          'X-Envai-Contract-Version': '3',
        },
        body: JSON.stringify({
          status: 'accepted',
          turn_id: currentTurn,
          ...(body.anonymize === true ? { anonymize: true } : {}),
        }),
      });
    });
    await openChat(page);
    await connect(page);

    const checkbox = page.getByRole('checkbox', { name: 'Anonimizza dati personali' });
    await expect(checkbox).not.toBeChecked();
    await checkbox.check();
    await expect(checkbox).toBeChecked();

    await page.getByLabel('Messaggio al team', { exact: true }).fill('Scrivi a alice@example.test');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();

    await expect(page.getByText('Scrivi a alice@example.test')).toHaveCount(0);

    await emit(page, [
      event(1, 'turn.started', { turn_id: turnId, input: 'Scrivi a [EMAIL_1]' }),
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
      event(3, 'agent.started', orchestrator, orchestrator),
      event(4, 'agent.text.delta', { delta: 'Risposta per [EMAIL_1].' }, orchestrator),
      event(5, 'turn.completed', {
        ...terminal,
        finish_reason: 'stop',
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    ]);

    await expect(page.getByText('Scrivi a [EMAIL_1]')).toBeVisible();
    await expect(
      page.getByText("Anonimizzazione applicata prima dell'invio al modello"),
    ).toBeVisible();
    await expect(page.getByText('alice@example.test')).toHaveCount(0);

    await page.getByLabel('Messaggio al team', { exact: true }).fill('fail bob@example.test');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
    await emit(page, [
      event(6, 'turn.started', { turn_id: secondTurnId, input: '' }, null, secondTurnId),
      event(
        7,
        'turn.dictionary.delta',
        { turn_id: secondTurnId, dictionary_revision: 0, dictionary_delta: {} },
        null,
        secondTurnId,
      ),
      event(
        8,
        'turn.failed',
        {
          turn_id: secondTurnId,
          usage,
          cost: 0,
          chat_usage: usage,
          chat_cost: 0,
          code: 'pii_preflight_failed',
          message: 'privacy preflight failed',
        },
        null,
        secondTurnId,
      ),
    ]);

    await expect(
      page.getByText('Anonimizzazione non riuscita · invio al modello bloccato'),
    ).toBeVisible();
    await expect(page.getByText('bob@example.test')).toHaveCount(0);
    expect(mock.unexpected).toEqual([]);
  });

  test('opt-in per-turn original data reveal fetches authoritative chat dictionary and renders inert plain text', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await page.route('**/api/v1/atp/v3/capabilities', async (route) => {
      await route.fulfill({
        status: 200,
        headers: { 'X-Envai-Contract-Version': '3' },
        json: {
          ...capabilities,
          features: ['replay', 'pii_anonymization'],
          event_types: [...capabilities.event_types, 'turn.dictionary.delta'],
        },
      });
    });
    mock.messageBody = { status: 'accepted', turn_id: turnId, anonymize: true };
    mock.messageGate = new Promise<void>((resolve) => {
      mock.releaseMessageGate = resolve;
    });
    mock.dictionaryBody = {
      chat_id: chatId,
      dictionary: {
        '[EMAIL_1]': '[click](https://evil.test) <script>alert(1)</script> [FULLNAME_1]',
        '[FULLNAME_1]': 'Mario Rossi',
      },
      dictionary_revision: 2,
    };

    await openChat(page);
    await connect(page);
    await page.getByLabel('Anonimizza dati personali', { exact: true }).check();
    await page.getByLabel('Messaggio al team', { exact: true }).fill('Scrivi a alice@example.test');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();
    await expect.poll(() => requestsEnding(mock, '/messages').length).toBe(1);

    await emit(page, [
      event(1, 'turn.started', { turn_id: turnId, input: 'Scrivi a [EMAIL_1]' }),
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
      event(3, 'agent.started', orchestrator, orchestrator),
      event(4, 'agent.text.delta', { delta: 'Risposta per [EMAIL_1] e [EMAIL_99].' }, orchestrator),
      event(5, 'agent.text.done', { text: 'Risposta per [EMAIL_1] e [EMAIL_99].' }, orchestrator),
      event(6, 'turn.completed', {
        ...terminal,
        finish_reason: 'stop',
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    ]);
    await expect(page.getByText('Anonimizzazione in corso', { exact: true })).toBeVisible();
    await expect(page.getByText('Scrivi a [EMAIL_1]')).toHaveCount(0);
    await expect(page.getByText('Risposta per [EMAIL_1] e [EMAIL_99].')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Mostra dati originali' })).toHaveCount(0);
    expect(requestsEnding(mock, '/dictionary')).toHaveLength(0);
    mock.releaseMessageGate?.();
    mock.messageGate = null;
    mock.releaseMessageGate = null;

    expect(requestsEnding(mock, '/dictionary')).toHaveLength(0);
    await expect(page.getByText('Scrivi a [EMAIL_1]')).toBeVisible();
    await expect(page.getByText('Risposta per [EMAIL_1] e [EMAIL_99].')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Mostra dati originali' })).toBeVisible();

    await page.getByRole('button', { name: 'Mostra dati originali' }).click();

    await expect(page.getByRole('button', { name: 'Nascondi dati originali' })).toBeVisible();
    const dictRequests = requestsEnding(mock, '/dictionary');
    expect(dictRequests).toHaveLength(1);
    expect(new URL(dictRequests[0]!.url).searchParams.get('turn_id')).toBeNull();
    expect(dictRequests[0]!.headers.authorization).toBe(`Bearer ${syntheticE2eToken}`);

    await expect(
      page.getByText('Scrivi a [click](https://evil.test) <script>alert(1)</script> [FULLNAME_1]'),
    ).toBeVisible();
    await expect(
      page.getByText(
        'Risposta per [click](https://evil.test) <script>alert(1)</script> [FULLNAME_1] e [EMAIL_99].',
      ),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'click' })).toHaveCount(0);
    expect(await page.evaluate(() => localStorage.getItem('envai_api_key'))).toBeNull();

    await page.getByRole('button', { name: 'Nascondi dati originali' }).click();
    await expect(page.getByRole('button', { name: 'Mostra dati originali' })).toBeVisible();
    await expect(page.getByText('Scrivi a [EMAIL_1]')).toBeVisible();
    expect(mock.unexpected).toEqual([]);
  });

  test('does not reveal partial assistant text after turn.completed when agent.text.done is absent', async ({
    page,
  }) => {
    const mock = await mockChatApi(page);
    await page.route('**/api/v1/atp/v3/capabilities', async (route) => {
      await route.fulfill({
        status: 200,
        headers: { 'X-Envai-Contract-Version': '3' },
        json: {
          ...capabilities,
          features: ['replay', 'pii_anonymization'],
          event_types: [...capabilities.event_types, 'turn.dictionary.delta'],
        },
      });
    });
    mock.messageBody = { status: 'accepted', turn_id: turnId, anonymize: true };
    mock.dictionaryBody = {
      chat_id: chatId,
      dictionary: {
        '[EMAIL_1]': 'alice@example.test',
        '[IBAN_1]': 'IT60X0542811101000000123456',
      },
      dictionary_revision: 1,
    };

    await openChat(page);
    await connect(page);
    await page.getByLabel('Anonimizza dati personali', { exact: true }).check();
    await page.getByLabel('Messaggio al team', { exact: true }).fill('Scrivi a alice@example.test');
    await page.getByRole('button', { name: 'Invia messaggio', exact: true }).click();

    await emit(page, [
      event(1, 'turn.started', { turn_id: turnId, input: 'Scrivi a [EMAIL_1]' }),
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
      event(3, 'agent.started', orchestrator, orchestrator),
      event(4, 'agent.text.delta', { delta: 'Parziale [IBAN_1]' }, orchestrator),
      event(5, 'turn.completed', {
        ...terminal,
        finish_reason: 'stop',
      }),
    ]);

    await page.getByRole('button', { name: 'Mostra dati originali' }).click();
    await expect(page.getByRole('button', { name: 'Nascondi dati originali' })).toBeVisible();
    await expect(page.getByText('Scrivi a alice@example.test')).toBeVisible();
    await expect(page.getByText('Parziale [IBAN_1]')).toBeVisible();
    await expect(page.getByText('Parziale IT60X0542811101000000123456')).toHaveCount(0);
    expect(mock.unexpected).toEqual([]);
  });
});
