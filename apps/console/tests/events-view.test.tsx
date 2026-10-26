import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityPeriod } from '@/components/activity/activity-period';
import { EventsView } from '@/components/activity/events-view';
import { getActivityLogs, getActivityUsage } from '@/lib/activity/service';
import {
  activityReportParams,
  isSafeReportKeyId,
  readActivityWindow,
} from '@/lib/activity/url-state';
import { ApiError } from '@/lib/api/errors';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { renderWithProviders, testCompany, testProject } from './helpers';
import { logEntry } from './overview-fixtures';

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

const logsMock = vi.mocked(getActivityLogs);
const usageMock = vi.mocked(getActivityUsage);
const period = { from: '2026-10-01', to: '2026-10-07' };
const initialQuery = 'from=2026-10-01&to=2026-10-07';
const logsPage = (page = 1, last = 1) => ({
  data: [logEntry({ id: `event-${page}`, type: 'turn.completed' })],
  meta: { current_page: page, last_page: last, per_page: 20, total: last === 1 ? 1 : 21 },
});

function setLocation(href: string) {
  navigation.params = new URL(href, 'https://console.example.com').searchParams;
  navigation.listeners.forEach((listener) => listener());
}

function currentParams() {
  return new URL(navigation.push.mock.calls.at(-1)?.[0], 'https://console.example.com')
    .searchParams;
}

beforeEach(() => {
  vi.clearAllMocks();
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
});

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
    'from=2026-01-01&to=2026-04-01',
  ])('rejects invalid URL windows: %s', (query) => {
    expect(readActivityWindow(new URLSearchParams(query))).toBeNull();
  });

  it('accepts exactly 90 inclusive UTC dates', () => {
    expect(readActivityWindow(new URLSearchParams('from=2026-01-01&to=2026-03-31'))).toEqual({
      from: '2026-01-01',
      to: '2026-03-31',
    });
  });

  it('validates draft dates without applying or clearing a valid window', async () => {
    const onApply = vi.fn();
    const { rerender } = renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-01-01' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(screen.getByLabelText('Dal')).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByText(/Scegli date valide/)).toBeInTheDocument();
    expect(onApply).not.toHaveBeenCalled();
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

describe('events route scope and URL state', () => {
  it.each(['missing-scope', 'missing-project', 'unconfirmed'])('never queries %s', (state) => {
    if (state === 'missing-scope') context.scope = null;
    if (state === 'missing-project') context.project = null;
    if (state === 'unconfirmed') context.status = 'loading';
    const { container } = renderWithProviders(<EventsView />);
    expect(container).toBeEmptyDOMElement();
    expect(logsMock).not.toHaveBeenCalled();
    expect(usageMock).not.toHaveBeenCalled();
  });

  it('loads events directly from the URL without requesting usage', async () => {
    navigation.params = new URLSearchParams(
      `${initialQuery}&api_key_id=key_web&type=agent.done&chat_id=chat-2&page=2`,
    );
    logsMock.mockResolvedValue(logsPage(2, 2));
    renderWithProviders(<EventsView />);
    expect(await screen.findByText('turn.completed')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Eventi' })).toBeInTheDocument();
    expect(screen.getByLabelText('ID chiave API')).toHaveValue('key_web');
    expect(screen.getByLabelText('Tipo esatto')).toHaveValue('agent.done');
    expect(screen.getByLabelText('ID chat')).toHaveValue('chat-2');
    expect(logsMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        projectId: testProject.id,
        window: period,
        filters: { type: 'agent.done', apiKeyId: 'key_web', chatId: 'chat-2' },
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

  it('uses UTC defaults when no report period is given', async () => {
    navigation.params = new URLSearchParams();
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(logsMock.mock.calls[0]?.[0].window).toEqual({ from: utcDaysAgo(29), to: utcToday() });
  });

  it('rejects a pasted secret locally without putting it into a request or navigation', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await userEvent.type(screen.getByLabelText('ID chiave API'), 'envai_sk_placeholder');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    expect(screen.getByLabelText('ID chiave API')).toHaveAttribute('aria-invalid', 'true');
    expect(
      screen.getByText('Inserisci l’ID della chiave API, non il token segreto.'),
    ).toBeInTheDocument();
    expect(navigation.push).not.toHaveBeenCalled();
    expect(logsMock).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(2));
    expect(screen.getByLabelText('ID chiave API')).toHaveValue('');
    expect(screen.queryByText('Inserisci l’ID della chiave API, non il token segreto.')).toBeNull();
  });

  it('fails closed on secret-looking URL keys and removes them through an explicit reset', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&api_key_id=envai_sk_placeholder`);
    renderWithProviders(<EventsView />);
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Inserisci l’ID della chiave API, non il token segreto.',
    );
    expect(logsMock).not.toHaveBeenCalled();
    expect(
      screen.getByRole('link', { name: 'Torna all’attività' }).getAttribute('href'),
    ).not.toContain('envai_sk_');
    await userEvent.click(screen.getByRole('button', { name: 'Rimuovi il filtro chiave' }));
    await screen.findByText('turn.completed');
    expect(currentParams().has('api_key_id')).toBe(false);
  });

  it('does not carry a secret-looking URL key through period changes', async () => {
    navigation.params = new URLSearchParams(`${initialQuery}&api_key_id=envai_sk_placeholder`);
    renderWithProviders(<EventsView />);
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    await screen.findByText('turn.completed');
    expect(currentParams().has('api_key_id')).toBe(false);
    expect(logsMock.mock.calls[0]?.[0].filters.apiKeyId).toBe('');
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
      api_key_id: 'key_web',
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

  it('paginates, applies trimmed filters and clears them through scoped URL navigation', async () => {
    logsMock.mockImplementation(async ({ page }) => logsPage(page, 2));
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    expect(screen.getByRole('button', { name: 'Precedente' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: 'Successiva' }));
    await screen.findByText('Pagina 2 di 2 · 21 eventi');
    expect(currentParams().get('page')).toBe('2');
    expect(screen.getByRole('button', { name: 'Successiva' })).toBeDisabled();
    await userEvent.click(screen.getByRole('button', { name: 'Precedente' }));
    await screen.findByText('Pagina 1 di 2 · 21 eventi');
    await userEvent.click(screen.getByRole('button', { name: 'Successiva' }));
    await screen.findByText('Pagina 2 di 2 · 21 eventi');
    await userEvent.type(screen.getByLabelText('Tipo esatto'), ' agent.done ');
    await userEvent.type(screen.getByLabelText('ID chiave API'), ' key-2 ');
    await userEvent.type(screen.getByLabelText('ID chat'), ' chat-2 ');
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() =>
      expect(logsMock.mock.calls.at(-1)?.[0].filters).toEqual({
        type: 'agent.done',
        apiKeyId: 'key-2',
        chatId: 'chat-2',
      }),
    );
    expect(Object.fromEntries(currentParams())).toEqual({
      company: testCompany.id,
      project: testProject.id,
      ...period,
      api_key_id: 'key-2',
      type: 'agent.done',
      chat_id: 'chat-2',
    });
    expect(screen.getByLabelText('Tipo esatto')).toHaveValue('agent.done');
    expect(logsMock.mock.calls.at(-1)?.[0].page).toBe(1);
    await userEvent.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    await waitFor(() => expect(screen.getByLabelText('Tipo esatto')).toHaveValue(''));
    expect(currentParams().has('api_key_id')).toBe(false);
    expect(currentParams().has('type')).toBe(false);
    expect(currentParams().has('chat_id')).toBe(false);
  });

  it('resets pagination on period changes and restores filters, dates and pages from URL updates', async () => {
    logsMock.mockImplementation(async ({ page }) => logsPage(page, 2));
    navigation.params = new URLSearchParams(`${initialQuery}&api_key_id=key_web&page=2`);
    renderWithProviders(<EventsView />);
    await screen.findByText('Pagina 2 di 2 · 21 eventi');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-10-02' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    await screen.findByText('Pagina 1 di 2 · 21 eventi');
    expect(currentParams().get('api_key_id')).toBe('key_web');
    expect(currentParams().has('page')).toBe(false);
    const nextHref = navigation.push.mock.calls.at(-1)?.[0];
    await userEvent.type(screen.getByLabelText('Tipo esatto'), 'unapplied');
    act(() => setLocation(`/events?${initialQuery}&api_key_id=key_web&page=2`));
    await screen.findByText('Pagina 2 di 2 · 21 eventi');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-01');
    expect(screen.getByLabelText('Tipo esatto')).toHaveValue('');
    act(() => setLocation(nextHref));
    await screen.findByText('Pagina 1 di 2 · 21 eventi');
    expect(screen.getByRole('button', { name: /^Periodo:/ })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-02');
  });

  it('closes details on URL history changes and never restores an obsolete selection', async () => {
    renderWithProviders(<EventsView />);
    const table = await screen.findByRole('table', { name: 'Eventi del progetto' });
    await userEvent.click(within(table).getByRole('row', { name: /^Apri dettagli/ }));
    expect(screen.getByRole('dialog', { name: 'Dettagli evento' })).toBeVisible();
    act(() => setLocation(`/events?${initialQuery}&chat_id=chat-2`));
    expect(screen.queryByRole('dialog')).toBeNull();
    await screen.findByRole('table', { name: 'Eventi del progetto' });
    expect(screen.getByLabelText('ID chat')).toHaveValue('chat-2');
    act(() => setLocation(`/events?${initialQuery}`));
    await screen.findByRole('table', { name: 'Eventi del progetto' });
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('refreshes and reapplies unchanged filters or periods without URL churn', async () => {
    renderWithProviders(<EventsView />);
    await screen.findByText('turn.completed');
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(2));
    await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(3));
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    await waitFor(() => expect(logsMock).toHaveBeenCalledTimes(4));
    expect(navigation.push).not.toHaveBeenCalled();
  });

  it('aborts interrupted project requests and clears drafts on scope changes', async () => {
    logsMock.mockImplementationOnce(() => new Promise(() => {}));
    const { rerender } = renderWithProviders(<EventsView />);
    const signal = logsMock.mock.calls[0]?.[0].signal;
    await userEvent.type(screen.getByLabelText('ID chat'), 'unapplied-chat');
    context.scope = { companyId: 'company-b', projectId: 'project-b' };
    context.project = { name: 'Secondo progetto' };
    rerender(<EventsView />);
    await screen.findByText('turn.completed');
    expect(signal?.aborted).toBe(true);
    expect(logsMock.mock.calls.at(-1)?.[0].projectId).toBe('project-b');
    expect(screen.getByLabelText('ID chat')).toHaveValue('');
    expect(screen.getByText('Secondo progetto')).toBeInTheDocument();
  });

  it('honors an existing navigation guard for filter changes and the activity backlink', async () => {
    const unregister = registerNavigationGuard({ pending: true, confirmLeave: () => false });
    try {
      renderWithProviders(<EventsView />);
      await screen.findByText('turn.completed');
      await userEvent.type(screen.getByLabelText('ID chat'), 'chat-2');
      await userEvent.click(screen.getByRole('button', { name: 'Applica filtri' }));
      expect(navigation.push).not.toHaveBeenCalled();
      expect(logsMock).toHaveBeenCalledTimes(1);
      expect(screen.getByLabelText('ID chat')).toHaveValue('chat-2');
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
