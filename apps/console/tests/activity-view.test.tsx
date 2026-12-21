import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityView } from '@/components/activity/activity-view';
import { ActivitySummaryView } from '@/components/activity/activity-summary-view';
import { ActivityChart } from '@/components/activity/activity-chart';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { ApiError } from '@/lib/api/errors';
import { getActivityObservability } from '@/lib/activity/observability';
import { observationReport } from './observability-fixtures';
import { getActivityUsage, getActivityLogs } from '@/lib/activity/service';
import { renderWithProviders, testCompany, testProject } from './helpers';
import { usageDay } from './overview-fixtures';

const navigation = vi.hoisted(() => ({
  params: new URLSearchParams(),
  push: vi.fn(),
  listeners: new Set<() => void>(),
  history: [] as string[],
}));
const context = vi.hoisted(() => ({
  scope: null as null | { companyId: string; projectId: string },
  project: null as null | { name: string },
  hrefFor: (path: string, extra: Record<string, string> = {}) =>
    `${path}?${new URLSearchParams({ company: 'company-demo', project: 'project-demo', ...extra })}`,
}));
vi.mock('next/navigation', async () => {
  const { useSyncExternalStore } = await import('react');
  return {
    useRouter: () => ({ push: navigation.push }),
    useSearchParams: () =>
      useSyncExternalStore(
        (listener) => {
          navigation.listeners.add(listener);
          return () => {
            navigation.listeners.delete(listener);
          };
        },
        () => navigation.params,
      ),
  };
});
vi.mock('@/lib/tenancy/project-context', () => ({ useProjectContext: () => context }));
vi.mock('@/lib/activity/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/service')>()),
  getActivityUsage: vi.fn(),
  getActivityLogs: vi.fn(),
}));
vi.mock('@/lib/activity/observability', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/observability')>()),
  getActivityObservability: vi.fn(),
}));
const observationsMock = vi.mocked(getActivityObservability);
const usageMock = vi.mocked(getActivityUsage);
const logsMock = vi.mocked(getActivityLogs);
const key = {
  api_key_id: 'key_demo_web',
  totals: [{ currency: 'USD', amount: '0.100000000000' }],
  invocation_count: 4,
  unknown_invocations: 1,
  not_submitted_invocations: 2,
  completion_count: 2,
  unknown_currency_observations: 0,
};
const report = () => [
  usageDay({
    date: '2026-10-22',
    invocation_count: 4,
    completion_count: 2,
    unknown_invocations: 1,
    not_submitted_invocations: 2,
    totals: [
      { currency: 'USD', amount: '0.100000000000' },
      { currency: 'EUR', amount: '1.000000000000' },
    ],
    by_api_key: [key],
  }),
  usageDay({
    date: '2026-10-23',
    invocation_count: 6,
    completion_count: 3,
    totals: [
      { currency: 'USD', amount: '0.200000000000' },
      { currency: 'EUR', amount: '2.000000000000' },
    ],
    by_api_key: [{ ...key, invocation_count: 6 }],
  }),
];
function restoreUrl(url: string) {
  navigation.params = new URLSearchParams(url.split('?')[1] ?? '');
  for (const listener of navigation.listeners) listener();
}
beforeEach(() => {
  vi.clearAllMocks();
  context.scope = { companyId: testCompany.id, projectId: testProject.id };
  context.project = { name: testProject.name };
  navigation.params = new URLSearchParams('from=2026-10-22&to=2026-10-23');
  navigation.history = [];
  navigation.push.mockImplementation((url: string) => {
    navigation.history.push(url);
    restoreUrl(url);
  });
  observationsMock.mockImplementation(async ({ window, apiKeyId }) =>
    observationReport(window, apiKeyId),
  );
  usageMock.mockImplementation(async ({ apiKeyId }) =>
    apiKeyId
      ? report().map((day) => ({
          ...day,
          invocation_count: 1,
          completion_count: 1,
          totals: [{ currency: 'USD', amount: '0.01' }],
        }))
      : report(),
  );
});

describe('observability dashboard and usage analysis', () => {
  it('shows operational charts and accounting highlights from their separate data sources', async () => {
    renderWithProviders(<ActivityView />);
    expect(await screen.findByRole('heading', { name: 'Flusso degli eventi' })).toBeInTheDocument();
    for (const title of [
      'Tipi di evento',
      'Chiamate strumenti osservate',
      'Fallimenti registrati',
      'Distribuzione delle durate',
      'Letture file e conoscenza',
    ])
      expect(screen.getByRole('heading', { name: title })).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Aggregazione server di tutte le righe/)).toBeInTheDocument();
    expect(observationsMock).toHaveBeenCalledTimes(1);
    expect(await screen.findByRole('link', { name: 'Analizza Spesa osservata' })).toHaveAttribute(
      'href',
      expect.stringContaining('metric=spend'),
    );
    expect(usageMock).toHaveBeenCalledTimes(1);
    expect(logsMock).not.toHaveBeenCalled();
    expect(screen.getByRole('link', { name: 'Analizza consumi e costi' })).toHaveAttribute(
      'href',
      expect.stringContaining(
        '/activity/explore?company=company-demo&project=project-demo&from=2026-10-22&to=2026-10-23',
      ),
    );
  });

  it('preserves period, key, currency and metric when moving to accounting and back', async () => {
    navigation.params.set('api_key_id', 'key_demo_web');
    navigation.params.set('currency', 'USD');
    navigation.params.set('metric', 'spend');
    const { rerender } = renderWithProviders(<ActivityView />);
    const target = (
      await screen.findByRole('link', { name: 'Analizza consumi e costi' })
    ).getAttribute('href')!;
    expect(target).toContain('api_key_id=key_demo_web&metric=spend&currency=USD');
    act(() => restoreUrl(target));
    rerender(<ActivityView mode="explore" />);
    expect(await screen.findByRole('heading', { name: 'Analisi consumi' })).toBeInTheDocument();
    expect(await screen.findByLabelText('Misura del grafico')).toHaveValue('spend');
    expect(screen.getByLabelText('Valuta')).toHaveValue('USD');
    const back = screen.getByRole('link', { name: 'Torna ad Attività' }).getAttribute('href')!;
    expect(back).toContain('metric=spend&currency=USD');
    act(() => restoreUrl(back));
    rerender(<ActivityView />);
    expect(await screen.findByRole('heading', { name: 'Flusso degli eventi' })).toBeInTheDocument();
    expect(screen.getByLabelText('ID chiave API')).toHaveValue('key_demo_web');
    await userEvent.click(screen.getByRole('button', { name: 'Mostra tutte le chiavi' }));
    await waitFor(() => expect(screen.getByLabelText('ID chiave API')).toHaveValue(''));
  });

  it('preserves project, period, key, day and grouping when drilling into a KPI', async () => {
    navigation.params.set('api_key_id', 'key_demo_web');
    navigation.params.set('day', '2026-10-22');
    navigation.params.set('group', 'week');
    const { rerender } = renderWithProviders(<ActivityView />);
    const link = await screen.findByRole('link', { name: 'Analizza Turni registrati' });
    expect(within(link).getByText('1')).toBeInTheDocument();
    const target = link.getAttribute('href')!;
    const expected = {
      company: 'company-demo',
      project: 'project-demo',
      from: '2026-10-22',
      to: '2026-10-23',
      api_key_id: 'key_demo_web',
      day: '2026-10-22',
      group: 'week',
      metric: 'turns',
    };
    expect(Object.fromEntries(new URLSearchParams(target.split('?')[1]))).toMatchObject(expected);
    act(() => restoreUrl(target));
    rerender(<ActivityView mode="explore" />);
    expect(await screen.findByRole('heading', { name: 'Riepilogo del 2026-10-22' })).toBeVisible();
    expect(screen.getByLabelText('Raggruppa grafici per')).toHaveValue('week');
  });

  it('combines known key/currency/window filters with client-side grouped usage and resets to days on drill-down', async () => {
    navigation.params.set('api_key_id', 'key_demo_web');
    navigation.params.set('metric', 'spend');
    navigation.params.set('currency', 'USD');
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findByRole('button', { name: '2026-10-22 · Spesa osservata: 0.01 USD' });
    const usageRequests = usageMock.mock.calls.length;
    const grouping = screen.getByLabelText('Raggruppa grafici per');
    await userEvent.selectOptions(grouping, 'week');
    expect(
      screen.getByRole('button', { name: '2026-10-22 – 2026-10-23 · Spesa osservata: 0.02 USD' }),
    ).toBeVisible();
    await userEvent.selectOptions(grouping, 'month');
    expect(usageMock).toHaveBeenCalledTimes(usageRequests);
    await userEvent.click(
      screen.getByRole('button', { name: '2026-10-22 – 2026-10-23 · Spesa osservata: 0.02 USD' }),
    );
    expect(grouping).toHaveValue('day');
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue(
      'key_demo_web',
    );
    expect(screen.getByLabelText('Valuta')).toHaveValue('USD');
    expect(navigation.params.get('from')).toBe('2026-10-22');
    expect(navigation.params.get('to')).toBe('2026-10-23');
  });

  it('groups event charts locally and keeps graphs and controls mounted on failed data refresh', async () => {
    renderWithProviders(<ActivityView />);
    await screen.findByRole('heading', { name: 'Flusso degli eventi' });
    await screen.findByRole('link', { name: 'Analizza Invocazioni' });
    const requests = observationsMock.mock.calls.length;
    const measure = screen.getByLabelText('Mostra nel grafico');
    await userEvent.selectOptions(measure, 'tool_start_count');
    const grouping = screen.getByLabelText('Raggruppa grafici per');
    await userEvent.selectOptions(grouping, 'week');
    const bar = screen.getByRole('button', {
      name: /^2026-10-22 – 2026-10-23 · Chiamate strumenti osservate:/,
    });
    expect(observationsMock).toHaveBeenCalledTimes(requests);
    observationsMock.mockRejectedValueOnce(new ApiError('network'));
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    expect(await screen.findByRole('status')).toHaveTextContent(
      'I dati già caricati restano visibili',
    );
    expect(bar).toBeVisible();
    expect(measure).toHaveValue('tool_start_count');
    expect(navigation.push).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() =>
      expect(screen.queryByText(/Aggiornamento non riuscito/)).not.toBeInTheDocument(),
    );
    await userEvent.click(bar);
    expect(grouping).toHaveValue('day');
  });

  it('honors dirty-navigation guards for usage and type drill-through links', async () => {
    const unregister = registerNavigationGuard({ pending: true, confirmLeave: () => false });
    try {
      renderWithProviders(<ActivityView />);
      expect(
        fireEvent.click(await screen.findByRole('link', { name: 'Analizza consumi e costi' })),
      ).toBe(false);
      expect(
        fireEvent.click(await screen.findByRole('link', { name: /^agent.tool.start: 2/ })),
      ).toBe(false);
      expect(navigation.push).not.toHaveBeenCalled();
    } finally {
      unregister();
    }
  });

  it('selects a day with a server aggregate, preserves scope in Eventi, and restores Back/Forward', async () => {
    renderWithProviders(<ActivityView />);
    await userEvent.click(
      await screen.findByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }),
    );
    const selected = navigation.history.at(-1)!;
    expect(
      await screen.findByRole('heading', { name: 'Grafici di dettaglio del 2026-10-22' }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(observationsMock.mock.calls.at(-1)?.[0].window).toEqual({
        from: '2026-10-22',
        to: '2026-10-22',
      }),
    );
    expect(await screen.findByRole('link', { name: /^agent.tool.start: 1/ })).toHaveAttribute(
      'href',
      expect.stringContaining('from=2026-10-22&to=2026-10-22&type=agent.tool.start'),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Mostra tutto il periodo' }));
    const cleared = navigation.history.at(-1)!;
    expect(
      screen.getByRole('heading', { name: 'Grafici di dettaglio dell’intero periodo' }),
    ).toBeInTheDocument();
    act(() => restoreUrl(selected));
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }),
    ).toHaveAttribute('aria-pressed', 'true');
    act(() => restoreUrl(cleared));
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }),
    ).toHaveAttribute('aria-pressed', 'false');
  });

  it('changes chart measures and duration scopes without new requests or invented timing', async () => {
    renderWithProviders(<ActivityView />);
    await screen.findByRole('heading', { name: 'Distribuzione delle durate' });
    const requests = observationsMock.mock.calls.length;
    await userEvent.selectOptions(screen.getByLabelText('Mostra nel grafico'), 'tool_start_count');
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Chiamate strumenti osservate: 2' }),
    ).toBeInTheDocument();
    await userEvent.selectOptions(
      screen.getByLabelText('Mostra nel grafico'),
      'file_read_start_count',
    );
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Chiamate di lettura: 1' }),
    ).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByLabelText('Ambito della durata'), 'turn_execution');
    expect(screen.getAllByText('1600 ms')).toHaveLength(3);
    expect(screen.getByText(/Non sono TTFT/)).toBeInTheDocument();
    expect(observationsMock).toHaveBeenCalledTimes(requests);
  });

  it('validates key secrets before URL changes, accepts arbitrary ID filters, and resets repeatedly', async () => {
    renderWithProviders(<ActivityView />);
    await screen.findByRole('heading', { name: 'Flusso degli eventi' });
    const input = screen.getByLabelText('ID chiave API');
    await userEvent.type(input, 'envai_sk_not_a_real_secret');
    await userEvent.click(screen.getByRole('button', { name: 'Filtra chiave' }));
    expect(screen.getByRole('alert')).toHaveTextContent('Usa soltanto un ID');
    expect(navigation.push).not.toHaveBeenCalled();
    await userEvent.clear(input);
    await userEvent.type(input, 'key_file_only');
    await userEvent.click(screen.getByRole('button', { name: 'Filtra chiave' }));
    await waitFor(() =>
      expect(observationsMock.mock.calls.at(-1)?.[0].apiKeyId).toBe('key_file_only'),
    );
    expect(screen.getByLabelText('ID chiave API')).toBe(input);
    expect(screen.queryByRole('alert')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Mostra tutte le chiavi' }));
    expect(input).toHaveValue('');
  });

  it('refreshes complete and selected-day reports and recovers from explicit API errors', async () => {
    observationsMock.mockRejectedValueOnce(new ApiError('network'));
    renderWithProviders(<ActivityView />);
    await userEvent.click(await screen.findByRole('button', { name: 'Riprova' }));
    await userEvent.click(
      await screen.findByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }),
    );
    await screen.findByRole('link', { name: /^agent.tool.start: 1/ });
    observationsMock.mockClear();
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(observationsMock).toHaveBeenCalledTimes(2));
  });

  it('never carries pending old-project data into a new scope and shows zero as observed zero', async () => {
    const { rerender } = renderWithProviders(<ActivityView />);
    await screen.findByRole('heading', { name: 'Flusso degli eventi' });
    observationsMock.mockImplementationOnce(() => new Promise(() => {}));
    const refresh = screen.getByRole('button', { name: 'Aggiorna' });
    expect(refresh).toHaveAttribute('title', 'Aggiorna');
    expect(refresh).toHaveTextContent(/^$/);
    expect(refresh.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
    await userEvent.click(refresh);
    expect(refresh).toBeDisabled();
    const signal = observationsMock.mock.calls.at(-1)?.[0].signal;
    observationsMock.mockImplementation(async ({ window, apiKeyId }) =>
      observationReport(window, apiKeyId, true),
    );
    context.scope = { companyId: 'other', projectId: 'empty' };
    rerender(<ActivityView />);
    expect(
      await screen.findByRole('button', { name: '2026-10-22 · Eventi osservati: 0' }),
    ).toBeInTheDocument();
    await waitFor(() => expect(signal?.aborted).toBe(true));
    expect(screen.getAllByText('Non osservato').length).toBeGreaterThan(0);
    expect(screen.queryByRole('link', { name: /^agent.tool.start/ })).toBeNull();
  });
});

describe('interactive activity', () => {
  it('does not query without confirmed scope, and never queries events on the analytics page', async () => {
    context.scope = null;
    const { container, rerender } = renderWithProviders(<ActivityView mode="explore" />);
    expect(container).toBeEmptyDOMElement();
    expect(usageMock).not.toHaveBeenCalled();
    context.scope = { companyId: testCompany.id, projectId: testProject.id };
    rerender(<ActivityView mode="explore" />);
    expect((await screen.findAllByText('0.3'))[0]).toBeInTheDocument();
    expect(logsMock).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Eventi' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Apri eventi correlati' })).toHaveAttribute(
      'href',
      expect.stringContaining('/events?'),
    );
  });

  it('changes measures and currencies without refetching usage or combining currencies', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findByRole('combobox', { name: 'Misura del grafico' });
    const initialRequests = usageMock.mock.calls.length;
    await userEvent.selectOptions(screen.getByLabelText('Misura del grafico'), 'turns');
    expect(
      screen.getByRole('group', { name: 'Andamento giornaliero · Turni registrati' }),
    ).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByLabelText('Misura del grafico'), 'spend');
    expect(screen.getByLabelText('Valuta')).toHaveValue('EUR');
    await userEvent.selectOptions(screen.getByLabelText('Valuta'), 'USD');
    expect(
      screen.getByRole('button', { name: '2026-10-22 · Spesa osservata: 0.1 USD' }),
    ).toBeInTheDocument();
    expect(usageMock).toHaveBeenCalledTimes(initialRequests);
  });

  it('selects days by chart, select and table; updates totals and related-event scope; clears selection', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await userEvent.click(
      await screen.findByRole('button', { name: '2026-10-22 · Invocazioni: 4' }),
    );
    expect(screen.getByRole('heading', { name: 'Riepilogo del 2026-10-22' })).toBeInTheDocument();
    const href =
      screen.getByRole('link', { name: 'Apri eventi correlati' }).getAttribute('href') ?? '';
    expect(href).toContain('from=2026-10-22&to=2026-10-22');
    await userEvent.selectOptions(screen.getByLabelText('Seleziona giorno'), '2026-10-23');
    expect(screen.getByRole('heading', { name: 'Riepilogo del 2026-10-23' })).toBeInTheDocument();
    await userEvent.click(screen.getByText('Leggi i dati giornalieri'));
    await userEvent.click(
      within(screen.getByRole('table')).getByRole('button', { name: '2026-10-23' }),
    );
    expect(screen.getByRole('heading', { name: 'Riepilogo del periodo' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: '2026-10-22 · Invocazioni: 4' }));
    await userEvent.click(screen.getByRole('button', { name: 'Mostra tutto il periodo' }));
    expect(screen.getByLabelText('Seleziona giorno')).toHaveValue('');
  });

  it('filters keys server-side and resets repeatedly without reviving an old filter', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await userEvent.click(
      await screen.findByRole('button', { name: 'Filtra consumi della chiave key_demo_web' }),
    );
    await waitFor(() => expect(usageMock.mock.calls.at(-1)?.[0].apiKeyId).toBe('key_demo_web'));
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue(
      'key_demo_web',
    );
    expect(screen.getByRole('link', { name: 'Apri eventi correlati' })).toHaveAttribute(
      'href',
      expect.stringContaining('api_key_id=key_demo_web'),
    );
    await userEvent.click(screen.getByRole('button', { name: 'Azzera selezione' }));
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue('');
    await userEvent.selectOptions(
      screen.getByRole('combobox', { name: 'Filtra per chiave API' }),
      'key_demo_web',
    );
    await userEvent.click(
      screen.getByRole('button', { name: 'Filtra consumi della chiave key_demo_web' }),
    );
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue('');
  });

  it('keeps key controls mounted and focused while an uncached filtered report loads', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findByLabelText('Misura del grafico');
    let resolve: ((days: ReturnType<typeof report>) => void) | undefined;
    usageMock.mockImplementationOnce(
      () =>
        new Promise((done) => {
          resolve = done;
        }),
    );
    const selector = screen.getByRole('combobox', { name: 'Filtra per chiave API' });
    await userEvent.selectOptions(selector, 'key_demo_web');
    expect(screen.getByText('Caricamento attività…')).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toBe(selector);
    expect(selector).toHaveFocus();
    await act(async () => resolve?.(report()));
    await screen.findByLabelText('Misura del grafico');
    expect(selector).toHaveFocus();
  });

  it('restores metric, key and day from Back/Forward URL updates', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findAllByText('0.3');
    await userEvent.selectOptions(screen.getByLabelText('Misura del grafico'), 'turns');
    const previous = navigation.history.at(-1)!;
    await userEvent.selectOptions(screen.getByLabelText('Seleziona giorno'), '2026-10-22');
    const next = navigation.history.at(-1)!;
    act(() => restoreUrl(previous));
    expect(screen.getByLabelText('Seleziona giorno')).toHaveValue('');
    expect(screen.getByLabelText('Misura del grafico')).toHaveValue('turns');
    act(() => restoreUrl(next));
    expect(screen.getByLabelText('Seleziona giorno')).toHaveValue('2026-10-22');
  });

  it('validates period edits, resets selected day on a new period and refreshes success', async () => {
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findAllByText('0.3');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-01-01' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(screen.getByText(/Scegli date valide/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    expect(screen.queryByText(/Scegli date valide/)).toBeNull();
    await screen.findByLabelText('Misura del grafico');
    const before = usageMock.mock.calls.length;
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(usageMock.mock.calls.length).toBeGreaterThan(before));
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    await waitFor(() => expect(usageMock.mock.calls.length).toBeGreaterThan(before + 1));
  });

  it('canonicalizes duplicate query parameters when applying a new period', async () => {
    navigation.params = new URLSearchParams(
      'company=company-demo&project=project-demo&from=2026-10-22&from=2026-10-23&to=2026-10-23&metric=invocations&currency=USD',
    );
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findByLabelText('Misura del grafico');
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-22');
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2026-10-23' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(navigation.push).toHaveBeenCalledTimes(1);
    expect(navigation.params.getAll('from')).toEqual(['2026-10-23']);
  });

  it('fails closed on invalid URL periods and recovers only through explicit reset', async () => {
    navigation.params = new URLSearchParams('from=invalid&to=2026-10-23');
    renderWithProviders(<ActivityView mode="explore" />);
    expect(usageMock).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Ripristina periodo' }));
    expect(await screen.findByRole('heading', { name: 'Analisi consumi' })).toBeInTheDocument();
  });

  it('blocks recognizable secrets in URL filters without issuing a request', () => {
    navigation.params.set('api_key_id', 'envai_sk_synthetic_not_a_real_credential');
    renderWithProviders(<ActivityView mode="explore" />);
    expect(
      screen.getByText('Usa soltanto un ID di chiave, mai un token segreto.'),
    ).toBeInTheDocument();
    expect(usageMock).not.toHaveBeenCalled();
  });

  it('honors navigation guards for analytics changes and invalid-period reset', async () => {
    const unregister = registerNavigationGuard({ pending: true, confirmLeave: () => false });
    try {
      const { rerender } = renderWithProviders(<ActivityView mode="explore" />);
      await screen.findByLabelText('Misura del grafico');
      await userEvent.selectOptions(screen.getByLabelText('Misura del grafico'), 'turns');
      expect(navigation.push).not.toHaveBeenCalled();
      expect(screen.getByLabelText('Misura del grafico')).toHaveValue('invocations');
      act(() => restoreUrl('/activity?from=invalid'));
      rerender(<ActivityView mode="explore" />);
      await userEvent.click(screen.getByRole('button', { name: 'Ripristina periodo' }));
      expect(navigation.push).not.toHaveBeenCalled();
    } finally {
      unregister();
    }
  });

  it('refreshes the filtered report and the independent key catalog together', async () => {
    navigation.params.set('api_key_id', 'key_demo_web');
    renderWithProviders(<ActivityView mode="explore" />);
    await screen.findByLabelText('Misura del grafico');
    usageMock.mockClear();
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    await waitFor(() => expect(usageMock).toHaveBeenCalledTimes(2));
    expect(usageMock.mock.calls.map(([input]) => input.apiKeyId)).toEqual([
      'key_demo_web',
      undefined,
    ]);
  });

  it('offers retry and aborts an interrupted old project without showing stale data', async () => {
    usageMock.mockRejectedValueOnce(new ApiError('network'));
    const { rerender } = renderWithProviders(<ActivityView mode="explore" />);
    await userEvent.click(await screen.findByRole('button', { name: 'Riprova' }));
    await screen.findAllByText('0.3');
    usageMock.mockImplementationOnce(() => new Promise(() => {}));
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    const signal = usageMock.mock.calls.at(-1)?.[0].signal;
    context.scope = { companyId: 'company-b', projectId: 'project-b' };
    context.project = { name: 'Secondo progetto' };
    rerender(<ActivityView mode="explore" />);
    expect(await screen.findByText('Secondo progetto')).toBeInTheDocument();
    await waitFor(() => expect(signal?.aborted).toBe(true));
    expect(usageMock.mock.calls.at(-1)?.[0].projectId).toBe('project-b');
  });
});

describe('activity metadata and exact values', () => {
  it('shows exact tiny costs, missing observations and signed chart values', async () => {
    const days = [
      usageDay({ date: '2026-10-22', totals: [{ currency: 'USD', amount: '0.000000000001' }] }),
    ];
    const { rerender } = renderWithProviders(
      <ActivitySummaryView
        days={days}
        allDays={days}
        apiKeyId=""
        selectedDay=""
        metric="spend"
        currency="USD"
        onChange={vi.fn()}
      />,
    );
    expect(screen.getAllByText('0.000000000001')[0]).toBeInTheDocument();
    await userEvent.click(screen.getByText('Leggi i dati giornalieri'));
    expect(screen.getByRole('table')).toBeVisible();
    rerender(
      <ActivityChart
        days={days}
        metric="spend"
        currency="EUR"
        selectedDay=""
        onSelectDay={vi.fn()}
      />,
    );
    expect(screen.getByText('Nessun costo osservato in questa valuta.')).toBeInTheDocument();
    rerender(
      <ActivityChart
        days={[usageDay({ totals: [{ currency: 'USD', amount: '-0.1' }] })]}
        metric="spend"
        currency="USD"
        selectedDay=""
        onSelectDay={vi.fn()}
      />,
    );
    expect(
      screen.getByText('I valori positivi e negativi sono separati dalla linea dello zero.'),
    ).toBeInTheDocument();
  });
});
