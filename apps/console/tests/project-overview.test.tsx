import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import type { QueryClient } from '@tanstack/react-query';
import overviewMessages from '../messages/it/overview.json';
import { ProjectOverview } from '@/components/project-overview';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { headerValue } from './mock-api';
import {
  createProvidersWrapper,
  createTestQueryClient,
  secondaryCompany,
  secondaryProject,
  setTenancyMock,
  testCompany,
  testProject,
  testUser,
} from './helpers';
import {
  recentCall,
  overviewAgent,
  overviewAgentSecond,
  overviewTeam,
  overviewWorkspace,
  setOverviewMock,
  usageDay,
} from './overview-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  pathname: '/dashboard',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

function wrapperFor(queryClient: QueryClient) {
  const Providers = createProvidersWrapper(queryClient);
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <Providers>
        <ProjectProvider user={testUser}>{children}</ProjectProvider>
      </Providers>
    );
  };
}

function renderOverview() {
  return render(<ProjectOverview />, { wrapper: wrapperFor(createTestQueryClient()) });
}

function tileFor(label: string): HTMLElement {
  const tile = screen.getByText(label).closest('div');
  if (tile === null) {
    throw new Error(`missing tile for ${label}`);
  }
  return tile;
}

function resourceRowFor(label: string): HTMLElement {
  const row = screen.getByRole('link', { name: label }).closest('li');
  if (row === null) {
    throw new Error(`missing resource row for ${label}`);
  }
  return row;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/dashboard';
  navigation.searchParams = new URLSearchParams('');
  setTenancyMock();
});

describe('ProjectOverview context', () => {
  it('omits redundant context and description from the overview header', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay()],
      recentCalls: [],
    });
    const { container } = renderOverview();

    expect(
      await screen.findByRole('heading', { level: 1, name: overviewMessages.title }),
    ).toBeInTheDocument();
    expect(screen.queryByText(testProject.name)).not.toBeInTheDocument();
    expect(screen.queryByText(testProject.description ?? '')).not.toBeInTheDocument();
    expect(screen.queryByText('ID progetto')).toBeNull();
    expect(screen.queryByText(testProject.id)).toBeNull();
    expect(screen.queryByText('Oggi · UTC')).toBeNull();
    expect(container.querySelector('.lucide-calendar-days')).toBeNull();
    expect(screen.queryByRole('navigation', { name: 'Contesto attivo' })).not.toBeInTheDocument();
    expect(screen.queryByText(testCompany.id)).toBeNull();
  });

  it('keeps the overview header compact even when a member project has no description', async () => {
    navigation.searchParams = new URLSearchParams(
      `company=${secondaryCompany.id}&project=${secondaryProject.id}`,
    );
    setOverviewMock({
      companies: [[{ ...secondaryCompany, role: 'user' }]],
      projects: [[secondaryProject]],
    });
    renderOverview();

    expect(
      await screen.findByRole('heading', { level: 1, name: overviewMessages.title }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Nessuna descrizione.')).not.toBeInTheDocument();
    expect(screen.queryByRole('navigation', { name: 'Contesto attivo' })).not.toBeInTheDocument();
    expect(screen.queryByText('Membro')).toBeNull();
  });

  it('never invents a company role the API did not return', async () => {
    setOverviewMock({
      companies: [[{ ...testCompany, role: undefined }]],
      projects: [[testProject]],
    });
    renderOverview();

    expect(
      await screen.findByRole('heading', { level: 1, name: overviewMessages.title }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Amministratore')).toBeNull();
    expect(screen.queryByText('Membro')).toBeNull();
    expect(screen.queryByText('Ruolo aziendale non disponibile')).toBeNull();
  });

  it('renders no overview before a scope is confirmed', async () => {
    setOverviewMock();
    const { container } = renderOverview();

    await waitFor(() => expect(container.textContent).toBe(''));
    expect(screen.queryByRole('heading', { name: overviewMessages.title })).toBeNull();
  });
});

describe('ProjectOverview activity', () => {
  it('shows only the settled EUR spend with calls and turns for the UTC day', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [
        usageDay({
          customer_cost: { currency: 'EUR', amount: '0.110000000000' },
          totals: [
            { currency: 'EUR', amount: '0.100000000000' },
            { currency: 'USD', amount: '1.250000000000' },
          ],
          invocation_count: 3,
          unknown_invocations: 1,
          not_submitted_invocations: 1,
          completion_count: 2,
        }),
      ],
    });
    renderOverview();

    await screen.findByText(overviewMessages.activity.spendLabel);
    expect(screen.getByText('0,11')).toBeInTheDocument();
    expect(screen.queryByText('1.250000000000')).not.toBeInTheDocument();
    expect(screen.getByText('€')).toBeInTheDocument();
    expect(screen.queryByText('USD')).not.toBeInTheDocument();
    expect(
      within(tileFor(overviewMessages.activity.invocationsLabel)).getByText('3'),
    ).toBeVisible();
    expect(within(tileFor(overviewMessages.activity.turnsLabel)).getByText('2')).toBeVisible();
    expect(screen.queryByText(/costo sconosciuto|tentativo non inviato/)).not.toBeInTheDocument();
    expect(screen.queryByText(overviewMessages.activity.mediaLabel)).not.toBeInTheDocument();
  });

  it('keeps media money separate from invocation spend without summing currencies', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [
        usageDay({
          customer_cost: { currency: 'EUR', amount: '1.000000000000' },
          totals: [{ currency: 'EUR', amount: '1.000000000000' }],
          invocation_count: 1,
          media: {
            customer_cost: { currency: 'EUR', amount: '2.200000000000' },
            totals: [{ currency: 'USD', amount: '2.500000000000' }],
            priced_observations: 2,
            unknown_observations: 1,
            unknown_currency_observations: 1,
            by_api_key: [],
          },
        }),
      ],
    });
    renderOverview();

    await screen.findByText(overviewMessages.activity.spendLabel);
    const spendTile = tileFor(overviewMessages.activity.spendLabel);
    const mediaBlock = screen
      .getByText(overviewMessages.activity.mediaLabel)
      .closest('section') as HTMLElement;
    expect(within(spendTile).getByText('1')).toBeVisible();
    expect(within(spendTile).queryByText('2.500000000000')).toBeNull();
    expect(within(mediaBlock).getByText('2,2')).toBeVisible();
    expect(screen.getAllByText('2,2')).toHaveLength(1);
    expect(screen.getByText('1 osservazione media senza costo')).toBeInTheDocument();
    expect(screen.getByText('1 osservazione media con valuta sconosciuta')).toBeInTheDocument();
  });

  it('never presents an unknown cost as a zero spend', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay({ invocation_count: 2, unknown_invocations: 2 })],
    });
    renderOverview();

    await screen.findByText(overviewMessages.activity.spendLabel);
    expect(screen.getByText(overviewMessages.activity.spendNoData)).toBeInTheDocument();
    expect(screen.queryByText(/costo sconosciuto/)).not.toBeInTheDocument();
    expect(within(tileFor(overviewMessages.activity.spendLabel)).queryByText('0')).toBeNull();
  });

  it('shows the empty state when no row matches the current UTC day', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay({ date: '2020-01-01', invocation_count: 4 })],
    });
    renderOverview();

    expect(await screen.findByText(overviewMessages.activity.states.empty)).toBeInTheDocument();
    expect(screen.queryByText('4')).toBeNull();
  });

  it('requests the single UTC day with the explicit project scope header', async () => {
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay()],
    });
    renderOverview();

    await screen.findByText(overviewMessages.activity.spendLabel);
    const usageRequest = mock.requests.find((request) => request.url.endsWith('/usage'));
    expect(usageRequest?.params).toMatchObject({ per_page: 1 });
    expect(String(usageRequest?.params.from)).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(usageRequest?.params.from).toBe(usageRequest?.params.to);
    expect(headerValue(usageRequest?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
  });

  it('retries only the failing activity read from its own error state', async () => {
    const user = userEvent.setup();
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: { status: 503, data: { error: { type: 'server_error', message: 'down' } } },
      recentCalls: [recentCall()],
    });
    renderOverview();

    expect(await screen.findByText('Servizio non disponibile')).toBeInTheDocument();
    expect(screen.getByText('mistralai/mistral-5-flash')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() =>
      expect(mock.requests.filter((request) => request.url.endsWith('/usage')).length).toBe(2),
    );
    expect(mock.requests.filter((request) => request.url.endsWith('/recent-calls')).length).toBe(1);
  });
});

describe('ProjectOverview resources', () => {
  it('keeps enlarged resource navigation behind the existing draft guard', async () => {
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderOverview();
    const link = await screen.findByRole('link', { name: 'Agenti' });
    expect(link).toHaveClass('after:inset-0');
    const confirmLeave = vi.fn(() => false);
    const unregister = registerNavigationGuard({ pending: false, confirmLeave });
    try {
      expect(fireEvent.click(link)).toBe(false);
      expect(confirmLeave).toHaveBeenCalledOnce();
    } finally {
      unregister();
    }
  });

  it('uses the singular resource label when there is exactly one agent', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      agents: [overviewAgent],
    });
    renderOverview();
    const card = await screen.findByRole('link', { name: /^Agente$/ });
    expect(within(card.closest('li') as HTMLElement).getByText('1')).toBeVisible();
  });

  it('counts the real resources and links the functional sections', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      agents: [overviewAgent, overviewAgentSecond],
      teams: [overviewTeam],
      workspaces: [overviewWorkspace],
    });
    renderOverview();

    await screen.findByText(overviewMessages.resources.title);
    expect(await within(resourceRowFor('Agenti')).findByText('2')).toBeVisible();
    expect(
      await within(resourceRowFor(overviewMessages.resources.teams)).findByText('1'),
    ).toBeVisible();
    expect(
      await within(resourceRowFor(overviewMessages.resources.workspaces)).findByText('1'),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Agenti' })).toHaveAttribute(
      'href',
      `/agents?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(screen.getByRole('link', { name: overviewMessages.resources.teams })).toHaveAttribute(
      'href',
      `/team?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(
      screen.getByRole('link', { name: overviewMessages.resources.workspaces }),
    ).toHaveAttribute('href', `/workspace?company=${testCompany.id}&project=${testProject.id}`);
  });

  it('marks a single unavailable count without breaking the other rows', async () => {
    const user = userEvent.setup();
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      agents: { status: 503, data: { error: { type: 'server_error', message: 'down' } } },
      teams: [overviewTeam],
      workspaces: [overviewWorkspace],
    });
    renderOverview();

    await screen.findByText(overviewMessages.resources.unavailable);
    expect(
      await within(resourceRowFor(overviewMessages.resources.teams)).findByText('1'),
    ).toBeVisible();
    expect(
      await within(resourceRowFor(overviewMessages.resources.workspaces)).findByText('1'),
    ).toBeVisible();

    const retry = within(resourceRowFor('Agenti')).getByRole('button', {
      name: 'Riprova',
    });
    expect(retry.closest('a')).toBeNull();
    expect(retry).toHaveClass('relative', 'z-10', 'min-h-11');
    await user.click(retry);
    await waitFor(() =>
      expect(mock.requests.filter((request) => request.url === '/agents').length).toBeGreaterThan(
        1,
      ),
    );
  });
});

describe('ProjectOverview recent calls', () => {
  it('shows recorded costs (including zero), model, provider and token counts instead of events', async () => {
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      recentCalls: [
        recentCall(),
        recentCall({
          id: 'ainv_zero',
          model: null,
          input_tokens: null,
          cost: { amount: '0.000000000000', currency: 'USD' },
          cost_provenance: 'provider_reported',
          customer_cost: null,
        }),
      ],
    });
    renderOverview();

    const calls = within(
      await screen.findByRole('table', { name: overviewMessages.calls.listLabel }),
    );
    expect(calls.getByText('mistralai/mistral-5-flash')).toBeInTheDocument();
    expect(calls.getAllByText(/openrouter/i)).toHaveLength(2);
    expect(calls.getByText('1200')).toBeVisible();
    expect(calls.getByText('0,0007 €')).toBeVisible();
    expect(calls.getByText('0 €')).toBeVisible();
    expect(screen.queryByText('turn.completed')).not.toBeInTheDocument();
    expect(mock.requests.some((request) => request.url.endsWith('/logs'))).toBe(false);
    const callsRequest = mock.requests.find((request) => request.url.endsWith('/recent-calls'));
    expect(headerValue(callsRequest?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
  });

  it('shows an honest empty state when there are no recorded costs', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      recentCalls: [],
    });
    renderOverview();
    expect(await screen.findByText(overviewMessages.calls.empty)).toBeInTheDocument();
  });

  it('keeps a failing recent-calls read independent from the rest of the overview', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay({ invocation_count: 7, completion_count: 5 })],
      recentCalls: { status: 503, data: { error: { type: 'server_error', message: 'down' } } },
    });
    renderOverview();

    expect(await screen.findByText('Servizio non disponibile')).toBeInTheDocument();
    expect(
      await within(tileFor(overviewMessages.activity.invocationsLabel)).findByText('7'),
    ).toBeVisible();
    expect(
      await within(tileFor(overviewMessages.activity.turnsLabel)).findByText('5'),
    ).toBeVisible();
  });
});

describe('ProjectOverview layout', () => {
  it('keeps KPI tiles, resources and recent calls in operational reading order', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay({ invocation_count: 3, completion_count: 2 })],
      recentCalls: [recentCall()],
      agents: [overviewAgent],
      teams: [overviewTeam],
      workspaces: [overviewWorkspace],
    });
    renderOverview();

    const spend = await screen.findByText(overviewMessages.activity.spendLabel);
    const resources = screen.getByText(overviewMessages.resources.title);
    const calls = await screen.findByText('mistralai/mistral-5-flash');
    expect(spend.compareDocumentPosition(resources) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(resources.compareDocumentPosition(calls) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(spend.closest('dl')?.className).toContain('sm:grid-cols-3');
  });
});
