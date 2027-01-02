import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { EventsView } from '@/components/activity/events-view';
import { getActivityObservability } from '@/lib/activity/observability';
import { getActivityLogs, getActivityUsage } from '@/lib/activity/service';
import {
  eventTypeLabel,
  eventTypeOptionLabel,
  getActivityEventTypes,
  knownEventTypes,
} from '@/lib/activity/events-catalog';
import {
  activityReportParams,
  isSafeReportKeyId,
  readActivityWindow,
} from '@/lib/activity/url-state';
import { listApiKeys } from '@/lib/apikeys/service';
import { listWorkspaces } from '@/lib/workspaces/service';
import { ApiError } from '@/lib/api/errors';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { renderWithProviders, testCompany, testProject, testUser } from './helpers';
import { logEntry } from './overview-fixtures';
import { observationReport } from './observability-fixtures';

const navigation = vi.hoisted(() => ({
  push: vi.fn(),
  params: new URLSearchParams(),
  listeners: new Set<() => void>(),
}));
const context = vi.hoisted(() => ({
  status: 'ready',
  scope: null as null | { companyId: string; projectId: string },
  project: null as null | { name: string },
  hrefFor: vi.fn(),
}));

vi.mock('next/navigation', async () => {
  const { useSyncExternalStore } = await import('react');
  return {
    useRouter: () => ({ push: navigation.push }),
    useSearchParams: () =>
      useSyncExternalStore(
        (listener) => {
          navigation.listeners.add(listener);
          return () => navigation.listeners.delete(listener);
        },
        () => navigation.params,
      ),
  };
});
vi.mock('@/lib/tenancy/project-context', () => ({ useProjectContext: () => context }));
vi.mock('@/lib/activity/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/service')>()),
  getActivityLogs: vi.fn(),
  getActivityUsage: vi.fn(),
}));
vi.mock('@/lib/activity/observability', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/observability')>()),
  getActivityObservability: vi.fn(),
}));
vi.mock('@/lib/activity/events-catalog', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/events-catalog')>()),
  getActivityEventTypes: vi.fn(),
}));
vi.mock('@/lib/workspaces/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/workspaces/service')>()),
  listWorkspaces: vi.fn(),
}));
vi.mock('@/lib/apikeys/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/apikeys/service')>()),
  listApiKeys: vi.fn(),
}));

const diagnosticsMock = vi.mocked(getActivityObservability);
const logsMock = vi.mocked(getActivityLogs);
const usageMock = vi.mocked(getActivityUsage);
const typesMock = vi.mocked(getActivityEventTypes);
const workspacesMock = vi.mocked(listWorkspaces);
const keysMock = vi.mocked(listApiKeys);
const period = { from: '2026-10-01', to: '2026-10-07' };
const initialQuery = 'from=2026-10-01&to=2026-10-07';
const logsPage = (page = 1, last = 1) => ({
  data: [logEntry({ id: `event-${page}`, type: 'turn.completed' })],
  meta: { current_page: page, last_page: last, per_page: 20, total: last === 1 ? 1 : 21 },
});
const workspaceDemo = {
  id: 'wsp_a',
  name: 'Workspace demo',
  metadata: {},
  created_at: '2026-03-07T09:00:00.000000Z',
  updated_at: '2026-03-07T09:00:00.000000Z',
};
const workspaceData = {
  id: 'wsp_b',
  name: 'Workspace dati',
  metadata: {},
  created_at: '2026-03-08T09:00:00.000000Z',
  updated_at: '2026-03-08T09:00:00.000000Z',
};
const keyWeb = {
  id: 'key_web',
  project_id: testProject.id,
  created_by_user_id: testUser.id,
  name: 'Chiave web',
  scopes: ['completions:write'] as ['completions:write'],
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-01T09:00:00.000000Z',
};
const keyMobile = {
  ...keyWeb,
  id: 'key_mobile',
  name: 'Chiave mobile',
  revoked_at: '2026-10-05T09:00:00.000000Z',
};

function setLocation(href: string) {
  navigation.params = new URL(href, 'https://console.example.com').searchParams;
  navigation.listeners.forEach((listener) => listener());
}

function currentParams() {
  return new URL(navigation.push.mock.calls.at(-1)?.[0], 'https://console.example.com')
    .searchParams;
}

function picker(label: string) {
  return screen.getByLabelText(label, { selector: 'button' });
}

async function openPicker(label: string) {
  await userEvent.click(picker(label));
}

async function toggleOption(pickerLabel: string, optionName: RegExp | string) {
  await openPicker(pickerLabel);
  const panel = screen.getByRole('dialog', { name: pickerLabel });
  await userEvent.click(within(panel).getByRole('checkbox', { name: optionName }));
  await userEvent.keyboard('{Escape}');
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal('IntersectionObserver', undefined);
  context.status = 'ready';
  context.scope = { companyId: testCompany.id, projectId: testProject.id };
  context.project = { name: testProject.name };
  context.hrefFor.mockImplementation((path: string, extra: Record<string, string> = {}) => {
    const params = new URLSearchParams({
      company: context.scope?.companyId ?? '',
      project: context.scope?.projectId ?? '',
      ...extra,
    });
    return `${path}?${params.toString()}`;
  });
  navigation.params = new URLSearchParams(initialQuery);
  navigation.push.mockImplementation((href: string) => setLocation(href));
  logsMock.mockResolvedValue(logsPage());
  diagnosticsMock.mockImplementation(async ({ window, apiKeyId, chatId }) => {
    const report = observationReport(window, apiKeyId);
    return { ...report, window: { ...report.window, chat_id: chatId || null } };
  });
  typesMock.mockResolvedValue(['turn.completed', 'agent.done', 'agent.tool.start']);
  workspacesMock.mockResolvedValue([workspaceDemo, workspaceData]);
  keysMock.mockResolvedValue([keyWeb, keyMobile]);
});

afterEach(() => vi.unstubAllGlobals());

describe('activity URL window and shared controls', () => {
  it.each([
    ' envai_sk_placeholder ',
    'sk-or-v1-placeholder',
    'sk-proj-placeholder',
    'sk-svcacct-placeholder',
    'sk-ant-placeholder',
    'sk-12345678901234567890placeholder',
    'Bearer placeholder',
    'eyJplaceholder.payload.signature',
  ])('recognizes a secret-looking value without exposing it: %s', (value) => {
    expect(isSafeReportKeyId(value)).toBe(false);
  });

  it.each(['', 'key_demo_web', '01j5abcdefghjkmnpqrstvwxyz', 'opaque:key/id'])(
    'accepts a metadata key identifier: %s',
    (value) => {
      expect(isSafeReportKeyId(value)).toBe(true);
    },
  );

  it('defaults to an inclusive 30 day UTC period only when both dates are absent', () => {
    expect(readActivityWindow(new URLSearchParams())).toEqual({
      from: utcDaysAgo(29),
      to: utcToday(),
    });
    expect(readActivityWindow(new URLSearchParams(initialQuery))).toEqual(period);
    expect(activityReportParams(period)).toEqual(period);
    expect(activityReportParams(period, 'key-1')).toEqual({ ...period, api_key_id: 'key-1' });
  });

  it.each([
    'from=2026-10-01',
    'to=2026-10-07',
    'from=&to=',
    'from=2026-02-30&to=2026-03-02',
    'from=2026-10-07&to=2026-10-01',
    'from=2026-01-01&to=2027-01-01',
  ])('rejects invalid URL windows: %s', (query) => {
    expect(readActivityWindow(new URLSearchParams(query))).toBeNull();
  });

  it('accepts exactly 365 inclusive UTC dates', () => {
    expect(readActivityWindow(new URLSearchParams('from=2026-01-01&to=2026-12-31'))).toEqual({
      from: '2026-01-01',
      to: '2026-12-31',
    });
  });

  it('validates draft dates without applying or clearing a valid window', async () => {
    const onApply = vi.fn();
    const { rerender } = renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2025-01-01' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(screen.getByLabelText('Dal')).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByText(/Scegli date valide/)).toBeInTheDocument();
    expect(onApply).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-01-01' } });
    fireEvent.change(screen.getByLabelText('Al'), { target: { value: '2026-01-03' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(onApply).toHaveBeenLastCalledWith({ from: '2026-01-01', to: '2026-01-03' });
    expect(screen.queryByText(/Scegli date valide/)).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    expect(onApply).toHaveBeenLastCalledWith({ from: utcDaysAgo(6), to: utcToday() });
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 30 giorni' }));
    expect(onApply).toHaveBeenLastCalledWith({ from: utcDaysAgo(29), to: utcToday() });
    rerender(
      <ActivityPeriod window={{ from: utcDaysAgo(29), to: utcToday() }} onApply={onApply} />,
    );
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    expect(screen.getByLabelText('Dal')).toHaveValue(utcDaysAgo(29));
  });
});

describe('event diagnostics', () => {
  it('keeps logs primary and fetches project, period, single key and chat only after opening', async () => {
    navigation.params = new URLSearchParams(
      initialQuery + '&api_key_id=key_web&chat_id=cht_demo&workspace_ids[0]=wsp_a',
    );
    renderWithProviders(<EventsView />);
    const table = await screen.findByRole('table', { name: 'Eventi del progetto' });
    const diagnostic = screen.getByText('Diagnostica eventi', { selector: 'summary' });
    expect(
      diagnostic.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      picker('Tipo').compareDocumentPosition(diagnostic) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(diagnosticsMock).not.toHaveBeenCalled();
    await userEvent.click(screen.getByText('Diagnostica eventi', { selector: 'summary' }));
    expect(await screen.findByRole('heading', { name: 'Letture file e conoscenza' })).toBeVisible();
    expect(screen.getByText(/si applicano solo alla tabella/)).toBeVisible();
    expect(screen.queryByText(/Conservazione configurata/)).not.toBeInTheDocument();
    expect(diagnosticsMock).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: testProject.id,
        window: period,
        apiKeyId: 'key_web',
        chatId: 'cht_demo',
      }),
    );
    const link = screen.getByRole('link', { name: /^agent.tool.start:/ });
    const href = new URL(link.getAttribute('href')!, 'https://console.example.com');
    expect(href.searchParams.get('types[0]')).toBe('agent.tool.start');
    expect(href.searchParams.get('workspace_ids[0]')).toBe('wsp_a');
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(diagnosticsMock).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('table', { name: 'Eventi del progetto' })).toBeVisible();
  });
});

describe('events route scope and URL state', () => {
  it.each(['missing-scope', 'missing-project', 'unconfirmed'])('never queries %s', (state) => {
    if (state === 'missing-scope') context.scope = null;
    if (state === 'missing-project') context.project = null;
    if (state === 'unconfirmed') context.status = 'loading';
    const { container } = renderWithProviders(<EventsView />);
    expect(container).toBeEmptyDOMElement();
    expect(logsMock).not.toHaveBeenCalled();
    expect(usageMock).not.toHaveBeenCalled();
    expect(typesMock).not.toHaveBeenCalled();
    expect(workspacesMock).not.toHaveBeenCalled();
    expect(keysMock).not.toHaveBeenCalled();
  });

  it('loads indexed plural URL filters directly and shows names instead of ids', async () => {
    navigation.params = new URLSearchParams(
      `${initialQuery}&types[0]=agent.done&api_key_ids[0]=key_web&chat_id=chat-2&page=2`,
    );
    logsMock.mockResolvedValue(logsPage(2, 2));
    renderWithProviders(<EventsView />);
    expect(await screen.findByText('turn.completed')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Eventi' })).toBeInTheDocument();
    expect(picker('Chiave API')).toHaveTextContent('Chiave web');
    expect(picker('Tipo')).toHaveTextContent('Agente completato');
    expect(picker('Chiave API')).not.toHaveTextContent('key_web');
    expect(picker('Tipo')).toHaveTextContent('Agente completato · agent.done');
    expect(logsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        projectId: testProject.id,
        window: period,
        filters: {
          types: ['agent.done'],
          workspaceIds: [],
          apiKeyIds: ['key_web'],
          chatId: 'chat-2',
        },
        page: 2,
      }),
    );
    expect(logsMock.mock.calls[0]?.[0].signal).toBeInstanceOf(AbortSignal);
    expect(usageMock).not.toHaveBeenCalled();
    const backlink = new URL(
      screen.getByRole('link', { name: 'Torna all’attività' }).getAttribute('href') ?? '',
      'https://console.example.com',
    );
    expect(backlink.pathname).toBe('/activity');
    expect(Object.fromEntries(backlink.searchParams)).toEqual({
      company: testCompany.id,
      project: testProject.id,
      ...period,
      api_key_id: 'key_web',
    });
  });

  it('reads legacy scalar type and api_key_id links as one-element selections', async () => {
    navigation.params = new URLSearchParams(
      `${initialQuery}&type=turn.completed&api_key_id=key_web`,
    );
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(logsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        filters: {
          types: ['turn.completed'],
          workspaceIds: [],
          apiKeyIds: ['key_web'],
          chatId: '',
        },
      }),
    );
    expect(picker('Tipo')).toHaveTextContent('Turno completato');
    expect(picker('Chiave API')).toHaveTextContent('Chiave web');
  });

  it('keeps a valid selected type from a legacy link even without a catalog entry', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&type=future.event`);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(logsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ filters: expect.objectContaining({ types: ['future.event'] }) }),
    );
    expect(picker('Tipo')).toHaveTextContent('future.event');
  });

  it('shows a generic removable fallback without ids for unavailable selected names', async () => {
    navigation.params = new URLSearchParams(
      `${initialQuery}&api_key_ids[0]=key_gone&workspace_ids[0]=wsp_gone`,
    );
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(picker('Chiave API')).toHaveTextContent('Nome non disponibile');
    expect(picker('Workspace')).toHaveTextContent('Nome non disponibile');
    expect(picker('Chiave API')).not.toHaveTextContent('key_gone');
    expect(picker('Workspace')).not.toHaveTextContent('wsp_gone');
    await openPicker('Chiave API');
    const panel = screen.getByRole('dialog', { name: 'Chiave API' });
    await userEvent.click(within(panel).getByRole('checkbox', { name: 'Nome non disponibile' }));
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(logsMock.mock.calls.at(-1)?.[0].filters.apiKeyIds).toEqual([]));
    expect(logsMock.mock.calls.at(-1)?.[0].filters.workspaceIds).toEqual(['wsp_gone']);
  });

  it('uses UTC defaults when no report period is given', async () => {
    navigation.params = new URLSearchParams();
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(logsMock.mock.calls[0]?.[0].window).toEqual({ from: utcDaysAgo(29), to: utcToday() });
    expect(typesMock.mock.calls[0]?.[0].window).toEqual({
      from: utcDaysAgo(29),
      to: utcToday(),
    });
  });

  it.each([
    'api_key_ids[0]=envai_sk_placeholder',
    'api_key_ids[1]=envai_sk_placeholder',
    'api_key_id=envai_sk_placeholder',
    'api_key_ids[]=key-a&api_key_ids[]=envai_sk_placeholder',
  ])(
    'fails closed on a secret-looking key anywhere in the URL without a request: %s',
    async (query) => {
      navigation.params = new URLSearchParams(`${initialQuery}&${query}`);
      renderWithProviders(<EventsView />);
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Il filtro chiave nell’indirizzo sembra un token segreto: usa solo ID di chiave API.',
      );
      expect(logsMock).not.toHaveBeenCalled();
      expect(
        screen.getByRole('link', { name: 'Torna all’attività' }).getAttribute('href'),
      ).not.toContain('envai_sk_');
      await userEvent.click(screen.getByRole('button', { name: 'Rimuovi i filtri non validi' }));
      await screen.findByText('turn.completed');
      for (const key of currentParams().keys()) {
        expect(key).not.toContain('api_key');
      }
    },
  );

  it.each([
    'types=alpha',
    'types[0]=alpha&types[2]=gamma',
    'types[0]=alpha&types[0]=beta',
    'type=alpha&types[]=beta',
    'api_key_id=key-a&api_key_ids[]=key-b',
    'types[]=',
    'types[]=ok&chat_id=',
  ])('fails closed on malformed, gapped, conflicting or empty URL filters: %s', async (query) => {
    navigation.params = new URLSearchParams(`${initialQuery}&${query}`);
    renderWithProviders(<EventsView />);
    expect(screen.getByRole('alert')).toHaveTextContent('I filtri nell’indirizzo non sono validi.');
    expect(logsMock).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Rimuovi i filtri non validi' }));
    await screen.findByText('turn.completed');
    expect(logsMock.mock.calls.at(-1)?.[0].filters).toEqual({
      types: [],
      workspaceIds: [],
      apiKeyIds: [],
      chatId: '',
    });
  });

  it('does not carry unsafe URL filters through period changes', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&api_key_ids[0]=envai_sk_placeholder`);
    renderWithProviders(<EventsView />);
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    await screen.findByText('turn.completed');
    for (const key of currentParams().keys()) {
      expect(key).not.toContain('api_key');
    }
    expect(logsMock.mock.calls[0]?.[0].filters.apiKeyIds).toEqual([]);
  });

  it('fails closed on an invalid period and resets explicitly while preserving scope and key', async () => {
    navigation.params = new URLSearchParams('from=invalid&to=2026-10-07&api_key_id=key_web');
    renderWithProviders(<EventsView />);
    expect(screen.getByRole('alert')).toHaveTextContent('Periodo nell’indirizzo non valido');
    expect(logsMock).not.toHaveBeenCalled();
    expect(screen.getByRole('link', { name: 'Torna all’attività' })).not.toHaveAttribute(
      'href',
      expect.stringContaining('from='),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Ripristina ultimi 30 giorni' }));
    await screen.findByText('turn.completed');
    expect(Object.fromEntries(currentParams())).toMatchObject({
      company: testCompany.id,
      project: testProject.id,
      from: utcDaysAgo(29),
      to: utcToday(),
      'api_key_ids[0]': 'key_web',
    });
  });

  it.each(['0', '-1', '1.5', '', '1e2', '9007199254740992'])(
    'does not request an invalid page %s',
    async (page) => {
      navigation.params = new URLSearchParams(`${initialQuery}&page=${page}`);
      renderWithProviders(<EventsView />);
      expect(screen.getByRole('alert')).toHaveTextContent('Pagina nell’indirizzo non valida');
      expect(logsMock).not.toHaveBeenCalled();
      await userEvent.click(screen.getByRole('button', { name: 'Torna alla prima pagina' }));
      await screen.findByText('turn.completed');
      expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1);
    },
  );

  it('keeps the API key backlink only when exactly one key is selected', async () => {
    navigation.params = new URLSearchParams(
      `${initialQuery}&api_key_ids[0]=key_web&api_key_ids[1]=key_mobile`,
    );
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    const backlink = screen.getByRole('link', { name: 'Torna all’attività' }).getAttribute('href');
    expect(backlink).not.toContain('api_key');
    expect(backlink).toContain(`from=${period.from}`);
  });
});

describe('events filter dropdowns and draft application', () => {
  it('applies several picks per dimension through the plural indexed URL contract', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await toggleOption('Tipo', /Turno completato/);
    await toggleOption('Tipo', /Agente completato/);
    await toggleOption('Workspace', /Workspace dati/);
    await toggleOption('Workspace', /Workspace demo/);
    await toggleOption('Chiave API', /Chiave web/);
    await toggleOption('Chiave API', /Chiave mobile/);
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalled());
    const applied = Object.fromEntries(currentParams());
    expect(applied).toEqual({
      company: testCompany.id,
      project: testProject.id,
      ...period,
      'types[0]': 'agent.done',
      'types[1]': 'turn.completed',
      'workspace_ids[0]': 'wsp_a',
      'workspace_ids[1]': 'wsp_b',
      'api_key_ids[0]': 'key_mobile',
      'api_key_ids[1]': 'key_web',
    });
    expect(logsMock.mock.calls.at(-1)?.[0].filters).toEqual({
      types: ['agent.done', 'turn.completed'],
      workspaceIds: ['wsp_a', 'wsp_b'],
      apiKeyIds: ['key_mobile', 'key_web'],
      chatId: '',
    });
    expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1);
    expect(picker('Tipo')).toHaveTextContent('2 selezionati');
    expect(picker('Workspace')).toHaveTextContent('2 selezionati');
    expect(picker('Chiave API')).toHaveTextContent('2 selezionati');
  });

  it('keeps draft picks unapplied until the apply button, without refetching or remounting', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await toggleOption('Tipo', /Turno completato/);
    expect(logsMock).toHaveBeenCalledTimes(1);
    expect(navigation.push).not.toHaveBeenCalled();
    expect(picker('Tipo')).toHaveTextContent('Turno completato');
  });

  it('refetches the same filters without URL churn when applying unchanged picks', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(2));
    expect(navigation.push).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(3));
    expect(navigation.push).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(4));
    expect(navigation.push).not.toHaveBeenCalled();
  });

  it('clears every dimension and resets pagination through azzera filtri', async () => {
    logsMock.mockImplementation(async ({ page }) => logsPage(page, 2));
    navigation.params = new URLSearchParams(
      `${initialQuery}&types[0]=agent.done&workspace_ids[0]=wsp_a&api_key_ids[0]=key_web&page=2`,
    );
    renderWithProviders(<EventsView />);
    await screen.findByText('1 di 21 eventi caricati');
    await userEvent.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    await waitFor(() => expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1));
    const cleared = currentParams();
    for (const key of cleared.keys()) {
      expect(key).not.toContain('types');
      expect(key).not.toContain('workspace_ids');
      expect(key).not.toContain('api_key_ids');
      expect(key).not.toContain('chat_id');
    }
    expect(picker('Tipo')).toHaveTextContent('Nessun filtro');
  });

  it('shows actual names and never raw ids inside the picker panels', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Workspace');
    const panel = screen.getByRole('dialog', { name: 'Workspace' });
    expect(within(panel).getByText('Workspace demo')).toBeVisible();
    expect(within(panel).getByText('Workspace dati')).toBeVisible();
    expect(panel).not.toHaveTextContent('wsp_a');
    expect(panel).not.toHaveTextContent('wsp_b');
    await userEvent.keyboard('{Escape}');
    await openPicker('Chiave API');
    const keyPanel = screen.getByRole('dialog', { name: 'Chiave API' });
    expect(within(keyPanel).getByText('Chiave web')).toBeVisible();
    expect(keyPanel).not.toHaveTextContent('key_web');
  });

  it('keeps a selected unknown type removable and re-sent exactly', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&types[0]=future.event`);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    expect(within(panel).getAllByText('future.event')).toHaveLength(1);
    const row = within(panel).getByText('future.event').closest('label') as HTMLElement;
    expect(within(row).getByRole('checkbox')).toBeChecked();
    await userEvent.click(within(row).getByRole('checkbox'));
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(logsMock.mock.calls.at(-1)?.[0].filters.types).toEqual([]));
    expect(currentParams().has('types[0]')).toBe(false);
  });

  it('renders the key catalog error and retry state distinctly', async () => {
    keysMock.mockRejectedValueOnce(new ApiError('server'));
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Chiave API');
    expect(screen.getByRole('alert')).toHaveTextContent('Elenco momentaneamente non disponibile.');
    await userEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() => expect(keysMock).toHaveBeenCalledTimes(2));
  });

  it('renders one activity backlink inside the page header without a UTC badge or footer hint', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    const backlinks = screen.getAllByRole('link', { name: 'Torna all’attività' });
    expect(backlinks).toHaveLength(1);
    const header = screen.getByRole('heading', { name: 'Eventi' }).closest('header');
    expect(header).not.toBeNull();
    expect(header).toContainElement(backlinks[0]!);
    expect(within(header as HTMLElement).queryByText('UTC')).toBeNull();
    expect(screen.queryByText(/Metadati in ordine dal più recente/)).toBeNull();
    expect(screen.queryByText(/non costituiscono un registro contabile/)).toBeNull();
  });

  it('reloads only the affected catalogs when the window or scope changes', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(typesMock).toHaveBeenCalledTimes(1);
    await toggleOption('Tipo', /Turno completato/);
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    await waitFor(() =>
      expect(typesMock).toHaveBeenLastCalledWith(
        expect.objectContaining({ window: { from: utcDaysAgo(6), to: utcToday() } }),
      ),
    );
    expect(picker('Tipo')).toHaveTextContent('Nessun filtro');
    expect(workspacesMock.mock.calls.every((call) => call[0].projectId === testProject.id)).toBe(
      true,
    );
  });
});

describe('events known type catalog', () => {
  it('keeps the full known catalog selectable while additional types are pending', async () => {
    typesMock.mockImplementation(() => new Promise<string[]>(() => {}));
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    expect(within(panel).getByText('Caricamento dei tipi aggiuntivi…')).toBeVisible();
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(knownEventTypes.length);
    await userEvent.click(within(panel).getByRole('checkbox', { name: /Turno completato/ }));
    expect(within(panel).getByRole('checkbox', { name: /Turno completato/ })).toBeChecked();
    expect(panel).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() =>
      expect(logsMock.mock.calls.at(-1)?.[0].filters.types).toEqual(['turn.completed']),
    );
  });

  it('shows the additional-types error with retry and keeps known options selectable', async () => {
    typesMock.mockRejectedValue(new ApiError('server'));
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    expect(within(panel).getByRole('alert')).toHaveTextContent(
      'Impossibile caricare i tipi aggiuntivi.',
    );
    expect(within(panel).getByRole('button', { name: 'Riprova' })).toBeVisible();
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(knownEventTypes.length);
    await userEvent.click(within(panel).getByRole('checkbox', { name: /Agente completato/ }));
    expect(within(panel).getByRole('checkbox', { name: /Agente completato/ })).toBeChecked();
    await userEvent.click(within(panel).getByRole('button', { name: 'Riprova' }));
    await waitFor(() => expect(typesMock).toHaveBeenCalledTimes(2));
    expect(within(panel).getByRole('alert')).toHaveTextContent(
      'Impossibile caricare i tipi aggiuntivi.',
    );
  });

  it('lists exactly the known catalog when no additional types are observed', async () => {
    typesMock.mockResolvedValue([]);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(knownEventTypes.length);
    expect(within(panel).getByRole('checkbox', { name: /Ping di connessione/ })).toBeVisible();
    expect(panel).not.toHaveTextContent('Nome non disponibile');
  });

  it('shows every known option as friendly name plus raw code', async () => {
    typesMock.mockResolvedValue([]);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    const boxes = within(panel).getAllByRole('checkbox');
    expect(boxes).toHaveLength(32);
    const labels = boxes.map((box) => box.closest('label')?.textContent ?? '');
    expect(labels).toEqual([...knownEventTypes].map((type) => eventTypeOptionLabel(type)));
    [...knownEventTypes].forEach((type, index) => {
      expect(labels[index]).toContain(type);
      expect(labels[index]).toContain(eventTypeLabel(type));
    });
  });

  it('renders literal composite option names independent of catalog helpers', async () => {
    typesMock.mockResolvedValue([]);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    expect(
      within(panel).getByRole('checkbox', { name: 'Turno completato · turn.completed' }),
    ).toBeVisible();
    expect(
      within(panel).getByRole('checkbox', { name: 'Avvio strumento · agent.tool.start' }),
    ).toBeVisible();
  });

  it('filters type options by friendly name and by raw code', async () => {
    typesMock.mockResolvedValue([]);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    const search = within(panel).getByRole('searchbox');
    await userEvent.type(search, 'turno completato');
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(1);
    expect(
      within(panel).getByRole('checkbox', { name: 'Turno completato · turn.completed' }),
    ).toBeVisible();
    await userEvent.clear(search);
    await userEvent.type(search, 'AGENT.TOOL.START');
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(1);
    expect(
      within(panel).getByRole('checkbox', { name: 'Avvio strumento · agent.tool.start' }),
    ).toBeVisible();
    await userEvent.clear(search);
    expect(within(panel).getAllByRole('checkbox')).toHaveLength(knownEventTypes.length);
  });

  it('offers observed future types after the known catalog and sends the raw selected value', async () => {
    typesMock.mockResolvedValue(['turn.control']);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await openPicker('Tipo');
    const panel = screen.getByRole('dialog', { name: 'Tipo' });
    const labels = within(panel)
      .getAllByRole('checkbox')
      .map((box) => box.closest('label')?.textContent ?? '');
    expect(labels).toHaveLength(knownEventTypes.length + 1);
    expect(labels.at(-1)).toBe('turn.control');
    const row = within(panel).getByText('turn.control').closest('label') as HTMLElement;
    await userEvent.click(row);
    expect(within(row).getByRole('checkbox')).toBeChecked();
    expect(panel).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() =>
      expect(logsMock.mock.calls.at(-1)?.[0].filters.types).toEqual(['turn.control']),
    );
    expect(currentParams().get('types[0]')).toBe('turn.control');
  });
});

describe('events chat context notice', () => {
  it('shows a removable notice without the raw chat id and keeps it on apply', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&chat_id=chat-2`);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    const notice = screen.getByText('Filtro chat dal collegamento attivo');
    expect(notice).not.toHaveTextContent('chat-2');
    await toggleOption('Tipo', /Agente completato/);
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalled());
    expect(currentParams().get('chat_id')).toBe('chat-2');
    expect(currentParams().get('types[0]')).toBe('agent.done');
  });

  it('drops only the chat restriction through the notice action', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&chat_id=chat-2&types[0]=agent.done`);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await userEvent.click(screen.getByRole('button', { name: 'Rimuovi filtro chat' }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalled());
    expect(currentParams().has('chat_id')).toBe(false);
    expect(currentParams().get('types[0]')).toBe('agent.done');
  });

  it('clears the chat restriction together with every other filter', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&chat_id=chat-2&types[0]=agent.done`);
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await userEvent.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    await waitFor(() => expect(navigation.push).toHaveBeenCalled());
    expect(currentParams().has('chat_id')).toBe(false);
    expect(currentParams().has('types[0]')).toBe(false);
  });
});

describe('events history, pagination and guards', () => {
  it('resets pagination on filter and period changes and restores state from URL updates', async () => {
    logsMock.mockImplementation(async ({ page }) => logsPage(page, 2));
    navigation.params = new URLSearchParams(`${initialQuery}&api_key_id=key_web&page=2`);
    renderWithProviders(<EventsView />);
    await screen.findByText('1 di 21 eventi caricati');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-10-02' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    await screen.findByText('1 di 21 eventi caricati');
    expect(currentParams().get('api_key_ids[0]')).toBe('key_web');
    expect(currentParams().has('page')).toBe(false);
    const nextHref = navigation.push.mock.calls.at(-1)?.[0];
    await toggleOption('Tipo', /Agente completato/);
    act(() => setLocation(`/events?${initialQuery}&api_key_id=key_web&page=2`));
    await screen.findByText('1 di 21 eventi caricati');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-01');
    expect(picker('Tipo')).toHaveTextContent('Nessun filtro');
    act(() => setLocation(nextHref));
    await screen.findByText('1 di 21 eventi caricati');
    expect(screen.getByRole('button', { name: /^Periodo:/ })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-02');
  });

  it('appends pages once without URL changes and preserves row order and details across the boundary', async () => {
    const callbacks: IntersectionObserverCallback[] = [];
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(callback: IntersectionObserverCallback) {
          callbacks.push(callback);
        }
        observe() {}
        disconnect() {}
      },
    );
    const pageOne = [
      logEntry({ id: 'newest', type: 'turn.started' }),
      logEntry({ id: 'overlap', type: 'agent.done' }),
    ];
    const pageTwo = [pageOne[1]!, logEntry({ id: 'oldest', type: 'turn.completed' })];
    logsMock.mockImplementation(async ({ page, filters }) => {
      if (filters.types.includes('turn.completed'))
        return { ...logsPage(), data: [logEntry({ id: 'filtered', type: 'turn.completed' })] };
      return {
        data: page === 1 ? pageOne : pageTwo,
        meta: { current_page: page, last_page: 2, per_page: 20, total: 3 },
      };
    });
    navigation.params = new URLSearchParams(`${initialQuery}&types[0]=agent.done`);
    renderWithProviders(<EventsView />);
    await screen.findByText('2 di 3 eventi caricati');
    await waitFor(() => expect(callbacks).toHaveLength(1));
    const notify = callbacks[0]!;
    act(() => {
      notify([{ isIntersecting: false } as IntersectionObserverEntry], {} as IntersectionObserver);
    });
    expect(logsMock).toHaveBeenCalledTimes(1);
    act(() => {
      notify([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
      notify([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
    });
    await screen.findByText('3 di 3 eventi caricati');
    expect(logsMock.mock.calls.map(([args]) => args.page)).toEqual([1, 2]);
    expect(navigation.push).not.toHaveBeenCalled();
    const table = screen.getByRole('table', { name: 'Eventi del progetto' });
    const rows = within(table).getAllByRole('row', { name: /^Apri dettagli/ });
    expect(rows.map((row) => row.getAttribute('aria-label'))).toEqual([
      'Apri dettagli turn.started · newest',
      'Apri dettagli agent.done · overlap',
      'Apri dettagli turn.completed · oldest',
    ]);
    await userEvent.click(rows[2]!);
    const dialog = screen.getByRole('dialog', { name: 'Dettagli evento' });
    expect(within(dialog).getByText('Evento 3 di 3 caricati')).toBeVisible();
    await userEvent.click(within(dialog).getByRole('button', { name: 'Evento precedente' }));
    expect(within(dialog).getByText('Evento 2 di 3 caricati')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('button', { name: 'Carica altri eventi' })).toBeNull();

    await toggleOption('Tipo', /Turno completato/);
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await screen.findByRole('row', { name: 'Apri dettagli turn.completed · filtered' });
    expect(screen.queryByRole('row', { name: /oldest|newest|overlap/ })).toBeNull();
    expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1);
    expect(currentParams().has('page')).toBe(false);
    act(() => setLocation(`/events?${initialQuery}&types[0]=agent.done`));
    await screen.findByText('2 di 3 eventi caricati');
    expect(screen.queryByRole('row', { name: /oldest|filtered/ })).toBeNull();
    expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1);
  });

  it('keeps loaded rows on a next-page error, retries manually, and refreshes from the initial page', async () => {
    let secondAttempt = 0;
    logsMock.mockImplementation(async ({ page }) => {
      if (page === 2 && secondAttempt++ === 0) throw new ApiError('network');
      return logsPage(page, 2);
    });
    renderWithProviders(<EventsView />);
    const initial = await screen.findByRole('row', { name: /event-1/ });
    await userEvent.click(screen.getByRole('button', { name: 'Carica altri eventi' }));
    const retry = await screen.findByRole('button', { name: 'Riprova a caricare altri eventi' });
    expect(initial).toBeVisible();
    expect(screen.queryByRole('row', { name: /event-2/ })).toBeNull();
    await userEvent.click(retry);
    await screen.findByRole('row', { name: /event-2/ });
    expect(initial).toBeVisible();
    expect(logsMock.mock.calls.map(([args]) => args.page)).toEqual([1, 2, 2]);
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await screen.findByRole('row', { name: /event-1/ });
    expect(screen.queryByRole('row', { name: /event-2/ })).toBeNull();
    expect(logsMock.mock.calls.map(([args]) => args.page)).toEqual([1, 2, 2, 1]);
  });

  it('closes details on URL history changes and never restores an obsolete selection', async () => {
    renderWithProviders(<EventsView />);
    const table = await screen.findByRole('table', { name: 'Eventi del progetto' });
    await userEvent.click(within(table).getByRole('row', { name: /^Apri dettagli/ }));
    expect(screen.getByRole('dialog', { name: 'Dettagli evento' })).toBeVisible();
    act(() => setLocation(`/events?${initialQuery}&chat_id=chat-2`));
    expect(screen.queryByRole('dialog', { name: 'Dettagli evento' })).toBeNull();
    await screen.findByRole('table', { name: 'Eventi del progetto' });
    expect(screen.getByText('Filtro chat dal collegamento attivo')).toBeInTheDocument();
    act(() => setLocation(`/events?${initialQuery}`));
    await screen.findByRole('table', { name: 'Eventi del progetto' });
    expect(screen.queryByRole('dialog', { name: 'Dettagli evento' })).toBeNull();
    expect(screen.queryByText('Filtro chat dal collegamento attivo')).toBeNull();
  });

  it('aborts interrupted project requests and clears drafts on scope changes', async () => {
    logsMock.mockImplementationOnce(() => new Promise(() => {}));
    const { rerender } = renderWithProviders(<EventsView />);
    const signal = logsMock.mock.calls[0]?.[0].signal;
    await toggleOption('Tipo', /Turno completato/);
    context.scope = { companyId: 'company-b', projectId: 'project-b' };
    context.project = { name: 'Secondo progetto' };
    rerender(<EventsView />);
    await screen.findByText('turn.completed');
    expect(signal?.aborted).toBe(true);
    expect(logsMock.mock.calls.at(-1)?.[0].projectId).toBe('project-b');
    expect(picker('Tipo')).toHaveTextContent('Nessun filtro');
    expect(screen.getByText('Secondo progetto')).toBeInTheDocument();
  });

  it('honors an existing navigation guard for filter changes and the activity backlink', async () => {
    const unregister = registerNavigationGuard({ pending: true, confirmLeave: () => false });
    try {
      renderWithProviders(<EventsView />);
      await screen.findByText('turn.completed');
      await toggleOption('Tipo', /Turno completato/);
      await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
      expect(navigation.push).not.toHaveBeenCalled();
      expect(logsMock).toHaveBeenCalledTimes(1);
      expect(picker('Tipo')).toHaveTextContent('Turno completato');
      const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
      fireEvent(screen.getByRole('link', { name: 'Torna all’attività' }), click);
      expect(click.defaultPrevented).toBe(true);
    } finally {
      unregister();
    }
  });
});

describe('events retrieval and safe details', () => {
  it('retries failures and renders a genuine empty state', async () => {
    logsMock.mockRejectedValueOnce(new ApiError('forbidden')).mockResolvedValue({
      data: [],
      meta: { current_page: 1, last_page: 1, per_page: 20, total: 0 },
    });
    renderWithProviders(<EventsView />);
    await userEvent.click(await screen.findByRole('button', { name: 'Riprova' }));
    expect(
      await screen.findByText('Nessun evento corrisponde ai filtri e al periodo.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('table', { name: 'Eventi del progetto' })).toBeNull();
    const empty = screen.getByText('Nessun evento corrisponde ai filtri e al periodo.');
    const diagnostic = screen.getByText('Diagnostica eventi', { selector: 'summary' });
    expect(
      diagnostic.compareDocumentPosition(empty) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(logsMock).toHaveBeenCalledTimes(2);
  });

  it('keeps details metadata-only and never puts hidden content in links', async () => {
    logsMock.mockResolvedValue({
      ...logsPage(),
      data: [
        logEntry({
          data: {
            model: 'model/demo',
            status: 'completed',
            duration_ms: 50,
            usage: { input_tokens: 10, output_tokens: 0, tool_calls: 1 },
            prompt: 'PRIVATE PROMPT',
            content: 'PRIVATE CONTENT',
            output: 'PRIVATE TOOL OUTPUT',
          },
        }),
      ],
    });
    renderWithProviders(<EventsView />);
    const table = await screen.findByRole('table', { name: 'Eventi del progetto' });
    await userEvent.click(within(table).getByRole('row', { name: /^Apri dettagli/ }));
    const sheet = screen.getByRole('dialog', { name: 'Dettagli evento' });
    expect(within(sheet).getByText('model/demo')).toBeVisible();
    expect(within(sheet).getByText('50')).toBeVisible();
    expect(screen.queryByText(/PRIVATE/)).toBeNull();
    expect(
      screen.getByRole('link', { name: 'Torna all’attività' }).getAttribute('href'),
    ).not.toContain('PRIVATE');
  });
});
