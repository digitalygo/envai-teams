import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { screen, waitFor } from '@testing-library/react';
import { AgentsView } from '@/components/agents/agents-view';
import { headerValue } from './mock-api';
import { setTenancyMock } from './helpers';
import {
  agentsRoutes,
  renderAgentsView,
  requestsToUrl,
  testAgentPrimary,
  testAgentSubagent,
} from './agents-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  prefetch: vi.fn(),
  back: vi.fn(),
  pathname: '/agents',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => navigation,
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

beforeEach(() => {
  vi.clearAllMocks();
  navigation.searchParams = new URLSearchParams('');
});

afterEach(() => {
  setTenancyMock();
});

describe('AgentsView list', () => {
  it('renders agents with mode, model and count', async () => {
    renderAgentsView(<AgentsView />);

    const row = await screen.findByText('ricerca-mercato').then((cell) => cell.closest('tr'));
    expect(row).not.toBeNull();
    expect(row).toHaveTextContent('Orchestratore');
    expect(row).toHaveTextContent('openai/gpt-5');
    expect(screen.getByText('bozze-testo')).toBeInTheDocument();
    expect(screen.getByText('revisione-legale')).toBeInTheDocument();
    expect(screen.getByText('Predefinito')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('3 agenti');
  });

  it('filters by name and mode', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />);
    await screen.findByText('ricerca-mercato');

    await user.type(screen.getByRole('searchbox'), 'bozze');
    expect(screen.queryByText('ricerca-mercato')).not.toBeInTheDocument();
    expect(screen.getByText('bozze-testo')).toBeInTheDocument();

    await user.clear(screen.getByRole('searchbox'));
    await user.selectOptions(screen.getByLabelText('Filtra per modalità'), 'primary');
    expect(screen.getByText('ricerca-mercato')).toBeInTheDocument();
    expect(screen.queryByText('bozze-testo')).not.toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText('Filtra per modalità'), 'all');
    expect(screen.getByText('bozze-testo')).toBeInTheDocument();
  });

  it('shows the filtered empty state without losing the create action', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />);
    await screen.findByText('ricerca-mercato');

    await user.type(screen.getByRole('searchbox'), 'inesistente');
    expect(screen.getByText('Nessun agente corrisponde ai filtri')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Crea agente' })).toBeInTheDocument();
  });

  it('shows the project empty state and navigates to the create editor', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: agentsRoutes({ agents: [] }) });

    await screen.findByText('Nessun agente nel progetto');
    const createButtons = screen.getAllByRole('button', { name: 'Crea agente' });
    await user.click(createButtons[0] as HTMLButtonElement);

    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('agent=new'));
  });

  it('shows an error state with retry when the list read fails', async () => {
    renderAgentsView(<AgentsView />, {
      routes: agentsRoutes().map((route) =>
        route.url === '/agents' ? { ...route, status: 503 } : route,
      ),
    });

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Servizio non disponibile');
    await userEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    await screen.findByRole('alert');
  });

  it('deletes an agent after confirmation with scope and csrf headers', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes(),
        { method: 'delete', url: `/agents/${testAgentPrimary.id}`, status: 204 },
      ],
    });
    await screen.findByText('ricerca-mercato');

    await user.click(screen.getByRole('button', { name: "Elimina l'agente ricerca-mercato" }));
    expect(screen.getByText("Eliminare l'agente?")).toBeInTheDocument();
    expect(screen.getByText(/verrà rimosso dal progetto/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Elimina agente' }));

    await waitFor(() => {
      expect(screen.queryByText('ricerca-mercato')).not.toBeInTheDocument();
    });
    const del = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'delete',
    );
    expect(del).toBeDefined();
    expect(headerValue(del?.headers ?? {}, 'X-Envai-Project-Id')).toBe(
      'prj_01j5abcdefghjkmnpqrstvwxyz',
    );
    expect(headerValue(del?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-test');
    expect(screen.queryByText("Eliminare l'agente?")).not.toBeInTheDocument();
  });

  it('keeps the row and shows a conflict alert when deletion conflicts', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes(),
        {
          method: 'delete',
          url: `/agents/${testAgentPrimary.id}`,
          status: 409,
          data: { error: { type: 'conflict', message: 'no' } },
        },
      ],
    });
    await screen.findByText('ricerca-mercato');

    await user.click(screen.getByRole('button', { name: "Elimina l'agente ricerca-mercato" }));
    await user.click(screen.getByRole('button', { name: 'Elimina agente' }));

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Conflitto di stato');
    expect(screen.getByText('ricerca-mercato')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Chiudi' }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('closes the delete dialog without deleting on cancel', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />);
    await screen.findByText('ricerca-mercato');

    await user.click(screen.getByRole('button', { name: "Elimina l'agente bozze-testo" }));
    await user.click(screen.getByRole('button', { name: 'Annulla' }));

    expect(screen.queryByText("Eliminare l'agente?")).not.toBeInTheDocument();
    expect(requestsToUrl(requests, `/agents/${testAgentSubagent.id}`)).toHaveLength(0);
    expect(screen.getByText('bozze-testo')).toBeInTheDocument();
  });

  it('does not flash the filtered list while loading', async () => {
    renderAgentsView(<AgentsView />, {
      routes: agentsRoutes().map((route) =>
        route.url === '/agents' && route.method === 'get' ? { ...route, delayMs: 120 } : route,
      ),
    });

    expect(await screen.findByText('Caricamento degli agenti in corso…')).toBeInTheDocument();
    expect(screen.queryByText('ricerca-mercato')).not.toBeInTheDocument();
    await screen.findByText('ricerca-mercato');
  });
});
