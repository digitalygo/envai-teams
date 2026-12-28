import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityView } from '@/components/activity/activity-view';
import { ActivitySummaryView } from '@/components/activity/activity-summary-view';
import { ActivityChart } from '@/components/activity/activity-chart';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { ApiError } from '@/lib/api/errors';
import { listCallActivity, type CallActivity } from '@/lib/activity/call-analytics';
import { listCallOptions } from '@/lib/calls/service';
import { listApiKeys } from '@/lib/apikeys/service';
import { renderWithProviders, testCompany, testProject } from './helpers';
import { usageDay } from './overview-fixtures';

const activeKey = 'key_01AAAAAAAAAAAAAAAAAAAAAAAA';
const retiredKey = 'key_01BBBBBBBBBBBBBBBBBBBBBBBB';
const navigation = vi.hoisted(() => ({
  params: new URLSearchParams(),
  push: vi.fn(),
  listeners: new Set<() => void>(),
}));
const context = vi.hoisted(() => ({
  scope: null as null | { companyId: string; projectId: string },
  project: { name: 'Progetto Demo' },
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
          return () => navigation.listeners.delete(listener);
        },
        () => navigation.params,
      ),
  };
});
vi.mock('@/lib/tenancy/project-context', () => ({ useProjectContext: () => context }));
vi.mock('@/lib/activity/call-analytics', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/activity/call-analytics')>()),
  listCallActivity: vi.fn(),
}));
vi.mock('@/lib/calls/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/calls/service')>()),
  listCallOptions: vi.fn(),
}));
vi.mock('@/lib/apikeys/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/apikeys/service')>()),
  listApiKeys: vi.fn(),
}));

const reports = vi.mocked(listCallActivity);
const options = vi.mocked(listCallOptions);
const keys = vi.mocked(listApiKeys);

function restoreUrl(url: string) {
  navigation.params = new URLSearchParams(url.split('?')[1] ?? '');
  for (const listener of navigation.listeners) listener();
}

function report(window: { from: string; to: string }): CallActivity {
  return {
    window: { ...window, timezone: 'UTC' },
    daily: [
      {
        date: window.from,
        call_count: 2,
        input_tokens: 60,
        output_tokens: 40,
        measured_input_calls: 2,
        measured_output_calls: 2,
        charged_calls: 1,
        customer_cost: { currency: 'EUR', amount: '0.010000000001' },
        provider_cost: { currency: 'EUR', amount: '0.020000000001' },
      },
      {
        date: window.to,
        call_count: 1,
        input_tokens: null,
        output_tokens: null,
        measured_input_calls: 0,
        measured_output_calls: 0,
        charged_calls: 0,
        customer_cost: null,
      },
    ],
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  context.scope = { companyId: testCompany.id, projectId: testProject.id };
  context.project = { name: 'Progetto Demo' };
  navigation.params = new URLSearchParams('from=2026-10-22&to=2026-10-23');
  navigation.push.mockImplementation((url: string) => restoreUrl(url));
  reports.mockImplementation(async ({ window }) => report(window));
  options.mockResolvedValue({
    models: ['lab/model-one', 'lab/model-two'],
    providers: ['deepseek', 'mistral'],
  });
  keys.mockResolvedValue([
    {
      id: activeKey,
      project_id: testProject.id,
      created_by_user_id: null,
      name: 'Produzione',
      scopes: ['completions:write'],
      created_at: '2026-10-22T00:00:00Z',
      expires_at: null,
      revoked_at: null,
    },
  ]);
});

describe('Activity call analytics', () => {
  it('shows calls, tokens, observed EUR cost and settled EUR debits without technical charts', async () => {
    renderWithProviders(<ActivityView />);
    const summary = await screen.findByRole('region', { name: 'Riepilogo dei consumi' });
    expect(within(summary).getAllByRole('link')).toHaveLength(4);
    expect(within(summary).getByText('0,010000000001 €')).toBeVisible();
    expect(within(summary).getByText('0,020000000001 €')).toBeVisible();
    expect(within(summary).getByText('3')).toBeVisible();
    expect(within(summary).getByText('100')).toBeVisible();
    expect(screen.getByText('Token input')).toBeVisible();
    expect(screen.getByText('Token output')).toBeVisible();
    expect(
      screen.queryByText(
        /Flusso degli eventi|Distribuzione delle durate|Aggregazione server|Tentativi inviati al provider/,
      ),
    ).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Apri chiamate' })).toHaveAttribute(
      'href',
      expect.stringContaining('/calls?'),
    );
    expect(screen.getByRole('button', { name: 'Aggiorna' })).toHaveClass('size-11', 'sm:size-8');
    expect(screen.getByRole('button', { name: 'Aggiorna' })).toHaveTextContent('');
  });

  it('applies labeled key and multiple model/provider choices together, preserves links and can reset', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ActivityView />);
    const select = screen.getByRole('combobox', { name: 'Filtra per chiave API' });
    await screen.findByRole('option', { name: 'Produzione' });
    expect(select).toHaveValue('');
    await user.selectOptions(select, activeKey);
    await user.click(screen.getByRole('button', { name: /Modelli/ }));
    await user.click(screen.getByRole('checkbox', { name: 'lab/model-one' }));
    await user.click(screen.getByRole('checkbox', { name: 'lab/model-two' }));
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: /Provider/ }));
    await user.click(screen.getByRole('checkbox', { name: 'DeepSeek' }));
    await user.keyboard('{Escape}');
    expect(reports.mock.calls.at(-1)?.[0].filters).toEqual({
      api_key_ids: [],
      models: [],
      providers: [],
    });
    await user.click(screen.getByRole('button', { name: 'Applica filtri' }));
    await waitFor(() =>
      expect(reports.mock.calls.at(-1)?.[0].filters).toEqual({
        api_key_ids: [activeKey],
        models: ['lab/model-one', 'lab/model-two'],
        providers: ['deepseek'],
      }),
    );
    expect(navigation.params.get('api_key_id')).toBe(activeKey);
    expect(screen.getByRole('link', { name: 'Apri chiamate' })).toHaveAttribute(
      'href',
      expect.stringContaining('api_key_ids%5B0%5D='),
    );
    const spendLink = await screen.findByRole('link', { name: 'Analizza Addebiti' });
    expect(spendLink.getAttribute('href')).toContain('models%5B1%5D=lab%2Fmodel-two');
    await user.click(screen.getByRole('button', { name: 'Azzera filtri' }));
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue('');
  });

  it('uses a legitimate retired ID in the URL while disallowing secrets and duplicate IDs', async () => {
    navigation.params.set('api_key_id', retiredKey);
    const { rerender } = renderWithProviders(<ActivityView />);
    expect(
      await screen.findByRole('option', { name: `Chiave non in elenco · ${retiredKey}` }),
    ).toBeVisible();
    expect(screen.getByRole('combobox', { name: 'Filtra per chiave API' })).toHaveValue(retiredKey);
    expect(reports.mock.calls[0]?.[0].filters.api_key_ids).toEqual([retiredKey]);
    act(() => restoreUrl('/activity?api_key_id=envai_sk_synthetic_secret'));
    rerender(<ActivityView />);
    expect(screen.getByText('I filtri attività nell’indirizzo non sono validi.')).toBeVisible();
    expect(screen.queryByText('envai_sk_synthetic_secret')).not.toBeInTheDocument();
    act(() => restoreUrl(`/activity?api_key_id=${retiredKey}&api_key_id=${activeKey}`));
    expect(screen.getByText('I filtri attività nell’indirizzo non sono validi.')).toBeVisible();
    expect(reports).toHaveBeenCalledTimes(1);
  });

  it('groups points without refetching, drills into a bucket and preserves date scope through Explore and Calls', async () => {
    const user = userEvent.setup();
    const { rerender } = renderWithProviders(<ActivityView />);
    await screen.findByRole('button', { name: '2026-10-22 · Chiamate AI: 2' });
    const baseCount = reports.mock.calls.length;
    const grouping = screen.getByLabelText('Raggruppa grafici per');
    await user.selectOptions(grouping, 'week');
    expect(
      screen.getByRole('button', { name: '2026-10-22 – 2026-10-23 · Chiamate AI: 3' }),
    ).toBeVisible();
    await user.selectOptions(grouping, 'month');
    expect(reports).toHaveBeenCalledTimes(baseCount);
    await user.click(
      screen.getByRole('button', { name: '2026-10-22 – 2026-10-23 · Chiamate AI: 3' }),
    );
    expect(grouping).toHaveValue('day');
    await user.click(screen.getByRole('button', { name: '2026-10-22 · Chiamate AI: 2' }));
    expect(screen.getByRole('link', { name: 'Apri chiamate' })).toHaveAttribute(
      'href',
      expect.stringContaining('from=2026-10-22&to=2026-10-22'),
    );
    const target = screen
      .getByRole('link', { name: 'Analizza Token osservati' })
      .getAttribute('href')!;
    act(() => restoreUrl(target));
    rerender(<ActivityView mode="explore" />);
    expect(await screen.findByRole('heading', { name: 'Analisi consumi' })).toBeVisible();
    expect(
      screen.getByRole('group', { name: 'Andamento giornaliero · Token osservati' }),
    ).toBeVisible();
    expect(
      screen.queryByRole('group', { name: 'Andamento giornaliero · Chiamate AI' }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Torna ad Attività' }).getAttribute('href')).toContain(
      'day=2026-10-22',
    );
    await user.click(screen.getByRole('button', { name: /Mostra tutto il periodo/ }));
    expect(navigation.params.get('day')).toBeNull();
  });

  it('keeps already-loaded data and draft filters on failed refresh, without navigating', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ActivityView />);
    const graph = await screen.findByRole('group', { name: 'Andamento giornaliero · Chiamate AI' });
    const key = screen.getByRole('combobox', { name: 'Filtra per chiave API' });
    await screen.findByRole('option', { name: 'Produzione' });
    await user.selectOptions(key, activeKey);
    reports.mockRejectedValueOnce(new ApiError('network'));
    await user.click(screen.getByRole('button', { name: 'Aggiorna' }));
    expect(await screen.findByText(/Aggiornamento non riuscito/)).toBeVisible();
    expect(graph).toBeVisible();
    expect(key).toHaveValue(activeKey);
    expect(navigation.push).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() =>
      expect(screen.queryByText(/Aggiornamento non riuscito/)).not.toBeInTheDocument(),
    );
  });

  it('does not request unconfirmed scope, retries initial failures and aborts previous project requests', async () => {
    context.scope = null;
    const { container, rerender } = renderWithProviders(<ActivityView />);
    expect(container.querySelector(':scope > :not([data-save-outcome-region])')).toBeNull();
    expect(reports).not.toHaveBeenCalled();
    context.scope = { companyId: testCompany.id, projectId: testProject.id };
    reports.mockRejectedValueOnce(new ApiError('network'));
    rerender(<ActivityView />);
    await userEvent.click(await screen.findByRole('button', { name: 'Riprova' }));
    await screen.findByRole('group', { name: 'Andamento giornaliero · Chiamate AI' });
    reports.mockImplementationOnce(() => new Promise(() => {}));
    await userEvent.click(screen.getByRole('button', { name: 'Aggiorna' }));
    const signal = reports.mock.calls.at(-1)?.[0].signal;
    context.scope = { companyId: 'company-b', projectId: 'project-b' };
    rerender(<ActivityView />);
    await waitFor(() => expect(signal?.aborted).toBe(true));
  });

  it('honors navigation guards for drill-through and period/filter updates', async () => {
    const unregister = registerNavigationGuard({ pending: true, confirmLeave: () => false });
    try {
      renderWithProviders(<ActivityView />);
      expect(fireEvent.click(await screen.findByRole('link', { name: 'Analizza Addebiti' }))).toBe(
        false,
      );
      await userEvent.selectOptions(screen.getByLabelText('Raggruppa grafici per'), 'week');
      expect(navigation.push).not.toHaveBeenCalled();
    } finally {
      unregister();
    }
  });

  it('validates period edits, clears date selection on a new period and canonicalizes duplicate bounds', async () => {
    navigation.params = new URLSearchParams(
      'from=2026-10-22&from=2026-10-23&to=2026-10-23&day=2026-10-22',
    );
    renderWithProviders(<ActivityView />);
    await screen.findByRole('button', { name: /Mostra tutto il periodo/ });
    await userEvent.click(screen.getByRole('button', { name: /^Periodo:/ }));
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-22');
    fireEvent.change(screen.getByLabelText('Dal'), { target: { value: '2025-01-01' } });
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(screen.getByText(/Scegli date valide/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Ultimi 7 giorni' }));
    expect(navigation.params.get('day')).toBeNull();
    expect(navigation.params.getAll('from')).toHaveLength(1);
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
