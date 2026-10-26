import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { useEffect } from 'react';
import { AgentsView } from '@/components/agents/agents-view';
import { headerValue } from './mock-api';
import { setTenancyMock } from './helpers';
import {
  agentDetailRoute,
  agentsRoutes,
  renderAgentsView,
  renderAgentsScoped,
  requestsToUrl,
  testAgentEmptyLists,
  testAgentPrimary,
  testAgentStringPermissions,
} from './agents-fixtures';
import type { ProjectContextValue } from '@/lib/tenancy/project-context';
import { useProjectContext } from '@/lib/tenancy/project-context';
import type { MockRoute } from './mock-api';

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

function clickLink(link: HTMLElement, init: MouseEventInit = {}): boolean {
  const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0, ...init });
  let preventedByHandler: boolean | undefined;
  const record = () => {
    preventedByHandler = click.defaultPrevented;
  };
  const swallow = (event: Event) => {
    event.preventDefault();
  };
  document.addEventListener('click', record);
  document.addEventListener('click', swallow);
  fireEvent(link, click);
  document.removeEventListener('click', record);
  document.removeEventListener('click', swallow);
  return preventedByHandler === true;
}

function ContextProbe({ capturedRef }: { capturedRef: { current: ProjectContextValue | null } }) {
  const context = useProjectContext();
  useEffect(() => {
    capturedRef.current = context;
  });
  return null;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.searchParams = new URLSearchParams(`agent=${testAgentPrimary.id}`);
});

afterEach(() => {
  setTenancyMock();
  vi.restoreAllMocks();
});

function putAgentRoute(body: unknown): MockRoute {
  return {
    method: 'put',
    url: `/agents/${testAgentPrimary.id}`,
    status: 200,
    data: { data: body },
  };
}

function deleteAgentRoute(status: number, data?: unknown): MockRoute {
  return {
    method: 'delete',
    url: `/agents/${testAgentPrimary.id}`,
    status,
    data,
  };
}

function editorRoutes(extra: MockRoute[] = []): MockRoute[] {
  return [...agentsRoutes(), agentDetailRoute(testAgentPrimary), ...extra];
}

function toolNameValues(): string[] {
  return screen
    .getAllByLabelText('Nome strumento')
    .map((input) => (input as HTMLInputElement).value);
}

describe('AgentEditorPage edit mode', () => {
  it('loads the agent and prefills every tab', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('ricerca-mercato');
    expect(screen.getByRole('textbox', { name: 'Descrizione' })).toHaveValue(
      'Agente orchestratore della ricerca.',
    );
    expect(screen.getByRole('combobox', { name: 'Modalità' })).toHaveValue('primary');
    expect(screen.queryByRole('tabpanel', { name: 'Strumenti' })).not.toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    expect(screen.getByRole('textbox', { name: 'Prompt di sistema' })).toHaveValue(
      testAgentPrimary.system_prompt,
    );

    await user.click(screen.getByRole('tab', { name: 'Configurazione' }));
    expect(screen.getByRole('textbox', { name: 'Configurazione' })).toHaveValue(
      '{\n  "style": "conciso"\n}',
    );

    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));
    expect(screen.getByRole('tabpanel', { name: 'Strumenti' })).toBeInTheDocument();
    expect(screen.queryByRole('tabpanel', { name: 'Generale' })).not.toBeInTheDocument();
    expect(toolNameValues()).toEqual(expect.arrayContaining(['read', 'wiki_search', 'send_email']));
  });

  it('keeps the prompt, json and tool name fields at a 16px base font for mobile zoom safety', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    const prompt = screen.getByRole('textbox', { name: 'Prompt di sistema' });
    expect(prompt.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(prompt.className).toContain('sm:text-sm');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const permissions = screen.getByRole('textbox', { name: 'Permessi' });
    expect(permissions.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(permissions.className).toContain('sm:text-sm');

    await user.click(screen.getByRole('tab', { name: 'Configurazione' }));
    const config = screen.getByRole('textbox', { name: 'Configurazione' });
    expect(config.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(config.className).toContain('sm:text-sm');

    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));
    for (const toolName of screen.getAllByLabelText('Nome strumento')) {
      expect(toolName.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
      expect(toolName.className).toContain('sm:text-sm');
    }
  });

  it('supports arrow key navigation between tabs', async () => {
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    const tablist = screen.getByRole('tablist', { name: "Sezioni dell'agente" });
    fireEvent.keyDown(tablist, { key: 'ArrowRight' });

    expect(screen.getByRole('tab', { name: 'Istruzioni' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(screen.getByRole('tab', { name: 'Istruzioni' })).toHaveFocus();

    fireEvent.keyDown(tablist, { key: 'ArrowLeft' });
    expect(screen.getByRole('tab', { name: 'Generale' })).toHaveFocus();

    fireEvent.keyDown(tablist, { key: 'End' });
    expect(screen.getByRole('tab', { name: 'Configurazione' })).toHaveFocus();

    fireEvent.keyDown(tablist, { key: 'Home' });
    expect(screen.getByRole('tab', { name: 'Generale' })).toHaveFocus();
  });

  it('offers catalog llm models without team entries and keeps the out-of-catalog model', async () => {
    renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes().map((route) =>
          route.url === '/models'
            ? {
                ...route,
                data: {
                  object: 'list',
                  data: [{ id: 'other/model', object: 'model', type: 'llm', deprecated: true }],
                  defaults: {},
                },
              }
            : route,
        ),
        agentDetailRoute(testAgentPrimary),
      ],
    });
    await screen.findByText('Modifica agente');

    const select = screen.getByRole('combobox', { name: 'Modello' }) as HTMLSelectElement;
    const values = Array.from(select.options).map((option) => option.value);
    expect(values).toEqual(['', 'openai/gpt-5', 'other/model']);
    expect(select.options[2]?.textContent).toContain('deprecato');
    expect(select).toHaveValue('openai/gpt-5');
  });

  it('saves only the changed prompt without touching the model', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute({ ...testAgentPrimary, system_prompt: 'Prompt nuovo.' }),
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Prompt di sistema' }), {
      target: { value: 'Prompt nuovo.' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ system_prompt: 'Prompt nuovo.' });
    expect(headerValue(put?.headers ?? {}, 'X-Envai-Project-Id')).toBe(
      'prj_01j5abcdefghjkmnpqrstvwxyz',
    );
  });

  it('keeps the editor usable when the model catalog is unavailable', async () => {
    renderAgentsView(<AgentsView />, {
      routes: agentsRoutes()
        .map((route) => (route.url === '/models' ? { ...route, status: 503 } : route))
        .concat(agentDetailRoute(testAgentPrimary)),
    });
    await screen.findByText('Modifica agente');

    expect(
      screen.getByText(
        'Catalogo modelli non disponibile. Puoi comunque modificare gli altri campi.',
      ),
    ).toBeInTheDocument();
    const select = screen.getByRole('combobox', { name: 'Modello' }) as HTMLSelectElement;
    expect(Array.from(select.options).map((option) => option.value)).toEqual(['', 'openai/gpt-5']);
  });

  it('ignores extra saves while a save request is pending', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        {
          method: 'put',
          url: `/agents/${testAgentPrimary.id}`,
          status: 200,
          delayMs: 150,
          data: { data: { ...testAgentPrimary, system_prompt: 'Prompt nuovo.' } },
        },
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Prompt di sistema' }), {
      target: { value: 'Prompt nuovo.' },
    });
    const save = screen.getByRole('button', { name: 'Salva modifiche' });
    await user.click(save);
    await user.click(save);

    await waitFor(() => {
      expect(save).toBeEnabled();
    });
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).filter(
        (request) => request.method === 'put',
      ),
    ).toHaveLength(1);
  });

  it('clears the dirty state after a successful save', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: editorRoutes([putAgentRoute({ ...testAgentPrimary, name: 'ricerca-mercato-2' })]),
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'ricerca-mercato-2' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('ricerca-mercato-2');
    });
    await user.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
  });

  it('blocks submit with inline errors and no request when json is invalid', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Permessi' }), {
      target: { value: '{non valido' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Correggi i campi evidenziati prima di salvare.',
    );
    expect(screen.getByText('Il JSON dei permessi non è valido.')).toBeInTheDocument();
    expect(screen.getByRole('tabpanel', { name: 'Permessi' })).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('rejects nested case-insensitive max_tokens locally without a request', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Configurazione' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Configurazione' }), {
      target: { value: '{"limits":{"Max_Tokens":42}}' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(
      screen.getByText('La configurazione non può contenere la chiave max_tokens.'),
    ).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('sends permission flips from the checkboxes in the update body', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute({
          ...testAgentPrimary,
          can_write_knowledge: false,
          can_write_skills: true,
        }),
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    await user.click(screen.getByRole('checkbox', { name: 'Può scrivere la wiki' }));
    await user.click(screen.getByRole('checkbox', { name: 'Può scrivere le skill' }));
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({
      can_write_knowledge: false,
      can_write_skills: true,
    });
  });

  it('reports no changes when the form matches the saved agent', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(await screen.findByText('Nessuna modifica da salvare.')).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('asks for confirmation before leaving with unsaved changes', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'cambiato' },
    });
    await user.click(screen.getByRole('button', { name: 'Annulla' }));

    expect(confirmSpy).toHaveBeenCalledWith(
      "Le modifiche non salvate andranno perse. Vuoi lasciare l'editor?",
    );
    expect(navigation.push).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    await user.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
  });

  it('deletes the agent from the editor and returns to the list', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([deleteAgentRoute(204)]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    expect(screen.getByText("Eliminare l'agente?")).toBeInTheDocument();
    const deleteDialog = screen.getByRole('dialog');
    await user.click(within(deleteDialog).getByRole('button', { name: 'Annulla' }));
    expect(screen.queryByText("Eliminare l'agente?")).not.toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).some(
        (request) => request.method === 'delete',
      ),
    ).toBe(false);

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    await user.click(screen.getByRole('button', { name: 'Elimina agente' }));

    await waitFor(() => {
      expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
    });
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).some(
        (request) => request.method === 'delete',
      ),
    ).toBe(true);
  });

  it('shows a conflict alert when the editor delete is rejected', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        deleteAgentRoute(409, { error: { type: 'conflict', message: 'orchestrator' } }),
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    await user.click(screen.getByRole('button', { name: 'Elimina agente' }));

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Conflitto di stato');
    expect(screen.getByText('Modifica agente')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });
  });

  it('shows a validation alert when the server rejects the update', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        {
          method: 'put',
          url: `/agents/${testAgentPrimary.id}`,
          status: 422,
          data: {
            error: { type: 'validation_error', message: 'bad', details: { name: ['taken'] } },
          },
        },
      ]),
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'ricerca-mercato-2' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Dati non validi');
  });
});

describe('AgentEditorPage create mode', () => {
  function createView() {
    navigation.searchParams = new URLSearchParams('agent=new');
    return renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes(),
        { method: 'post', url: '/agents', status: 201, data: { data: testAgentPrimary } },
      ],
    });
  }

  it('creates an agent with the full payload and opens the saved detail', async () => {
    const user = userEvent.setup();
    const { requests } = createView();
    await screen.findByText('Nuovo agente');

    await user.type(screen.getByRole('textbox', { name: 'Nome' }), 'nuovo-agente');
    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    await user.type(
      screen.getByRole('textbox', { name: 'Prompt di sistema' }),
      'Prompt del nuovo agente.',
    );
    await user.click(screen.getByRole('button', { name: 'Crea agente' }));

    await waitFor(() => {
      expect(navigation.push).toHaveBeenCalledWith(
        expect.stringContaining(`agent=${testAgentPrimary.id}`),
      );
    });
    const post = requestsToUrl(requests, '/agents').find((request) => request.method === 'post');
    expect(post?.data).toEqual({
      name: 'nuovo-agente',
      description: null,
      system_prompt: 'Prompt del nuovo agente.',
      model: null,
      mode: 'primary',
      tools_enabled: [],
      external_tools_enabled: [],
      permissions: [],
      can_write_knowledge: false,
      can_write_skills: false,
      config: [],
    });
  });

  it('blocks create submission without name and prompt', async () => {
    const user = userEvent.setup();
    const { requests } = createView();
    await screen.findByText('Nuovo agente');

    await user.click(screen.getByRole('button', { name: 'Crea agente' }));

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Correggi i campi evidenziati prima di salvare.',
    );
    expect(screen.getByText("Inserisci un nome per l'agente.")).toBeInTheDocument();
    expect(screen.getByRole('tabpanel', { name: 'Generale' })).toBeInTheDocument();
    expect(requestsToUrl(requests, '/agents').some((request) => request.method === 'post')).toBe(
      false,
    );
  });
});

describe('AgentEditorPage tools', () => {
  it('assigns the native cron server tool only after explicit selection', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute({
          ...testAgentPrimary,
          tools_enabled: [...testAgentPrimary.tools_enabled, { name: 'cron' }],
        }),
      ]),
    });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));

    const serverTools = within(screen.getByRole('region', { name: 'Strumenti integrati' }));
    const clientTools = within(screen.getByRole('region', { name: 'Strumenti client' }));
    expect(
      serverTools.getAllByLabelText<HTMLInputElement>('Nome strumento').map((input) => input.value),
    ).not.toContain('cron');
    expect(serverTools.getByText('Strumenti server disponibili')).toBeInTheDocument();
    expect(clientTools.queryByRole('button', { name: 'Aggiungi lo strumento cron' })).toBeNull();

    await user.click(serverTools.getByRole('button', { name: 'Aggiungi lo strumento cron' }));
    expect(
      serverTools.getAllByLabelText<HTMLInputElement>('Nome strumento').map((input) => input.value),
    ).toContain('cron');
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled(),
    );
    const update = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(update?.data).toEqual({
      tools_enabled: [...testAgentPrimary.tools_enabled, { name: 'cron' }],
    });
    expect(requestsToUrl(requests, '/tools').filter((request) => request.method !== 'get')).toEqual(
      [],
    );
  });

  it('adds suggested client tools and manual entries, and removes entries', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));
    expect(toolNameValues()).toEqual(expect.arrayContaining(['read', 'wiki_search', 'send_email']));
    expect(toolNameValues()).not.toContain('lookup_order');

    await user.click(screen.getByRole('button', { name: 'Aggiungi lo strumento lookup_order' }));
    expect(toolNameValues()).toContain('lookup_order');
    expect(
      screen.queryByRole('button', { name: 'Aggiungi lo strumento send_email' }),
    ).not.toBeInTheDocument();

    const firstAddInput = screen.getAllByPlaceholderText('Nome del nuovo strumento')[0];
    expect(firstAddInput).toBeDefined();
    const firstForm = firstAddInput?.closest('form');
    await user.type(firstAddInput as HTMLInputElement, 'execute');
    await user.click(within(firstForm as HTMLElement).getByRole('button', { name: 'Aggiungi' }));
    expect(toolNameValues()).toContain('execute');

    await user.click(screen.getByRole('button', { name: 'Rimuovi lo strumento read' }));
    expect(toolNameValues()).not.toContain('read');
  });
});

describe('AgentEditorPage real api json containers', () => {
  it('loads empty list permissions and config and saves a prompt-only update', async () => {
    const user = userEvent.setup();
    navigation.searchParams = new URLSearchParams(`agent=${testAgentEmptyLists.id}`);
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentEmptyLists] }),
        agentDetailRoute(testAgentEmptyLists),
        {
          method: 'put',
          url: `/agents/${testAgentEmptyLists.id}`,
          status: 200,
          data: { data: { ...testAgentEmptyLists, system_prompt: 'Prompt nuovo.' } },
        },
      ],
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    expect(screen.getByRole('textbox', { name: 'Permessi' })).toHaveValue('[]');
    await user.click(screen.getByRole('tab', { name: 'Configurazione' }));
    expect(screen.getByRole('textbox', { name: 'Configurazione' })).toHaveValue('[]');

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'Prompt di sistema' }), {
      target: { value: 'Prompt nuovo.' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentEmptyLists.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ system_prompt: 'Prompt nuovo.' });
  });

  it('reports no changes for a string list permissions agent without sending a put', async () => {
    const user = userEvent.setup();
    navigation.searchParams = new URLSearchParams(`agent=${testAgentStringPermissions.id}`);
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentStringPermissions] }),
        agentDetailRoute(testAgentStringPermissions),
      ],
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    expect(screen.getByRole('textbox', { name: 'Permessi' })).toHaveValue(
      '[\n  "chat:read",\n  "memory:write"\n]',
    );
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(await screen.findByText('Nessuna modifica da salvare.')).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentStringPermissions.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });
});

describe('AgentEditorPage cached navigation', () => {
  it('remounts the form per resource so agent B never inherits the draft of agent A', async () => {
    const { rerenderAgents } = renderAgentsScoped(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentPrimary, testAgentEmptyLists] }),
        agentDetailRoute(testAgentPrimary),
        agentDetailRoute(testAgentEmptyLists),
      ],
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'bozza-non-salvata' },
    });
    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('bozza-non-salvata');

    navigation.searchParams = new URLSearchParams(`agent=${testAgentEmptyLists.id}`);
    rerenderAgents(<AgentsView />);
    await screen.findByText(testAgentEmptyLists.id);
    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('agente-minimo');

    navigation.searchParams = new URLSearchParams(`agent=${testAgentPrimary.id}`);
    rerenderAgents(<AgentsView />);
    await screen.findByText(testAgentPrimary.id);
    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('ricerca-mercato');
  });
});

describe('AgentEditorPage leave and pending guards', () => {
  function delayedPutRoute(): MockRoute {
    return {
      method: 'put',
      url: `/agents/${testAgentPrimary.id}`,
      status: 200,
      delayMs: 150,
      data: { data: testAgentPrimary },
    };
  }

  it('guards the header back link through the shared registry on decline and accept', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'cambiato' },
    });
    const backLink = screen.getByRole('link', { name: "Torna all'elenco degli agenti" });
    expect(clickLink(backLink)).toBe(true);
    expect(confirmSpy).toHaveBeenCalledWith(
      "Le modifiche non salvate andranno perse. Vuoi lasciare l'editor?",
    );
    expect(navigation.push).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    expect(clickLink(backLink)).toBe(false);
    confirmSpy.mockRestore();
  });

  it('blocks the back link and context switches while a save is pending without asking', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    const user = userEvent.setup();
    const capturedRef: { current: ProjectContextValue | null } = { current: null };
    const { requests } = renderAgentsView(
      <>
        <AgentsView />
        <ContextProbe capturedRef={capturedRef} />
      </>,
      { routes: editorRoutes([delayedPutRoute()]) },
    );
    await screen.findByText('Modifica agente');
    navigation.replace.mockClear();

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'nuovo-nome' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Annulla' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Elimina' })).toBeDisabled();
    const backLink = screen.getByRole('link', { name: "Torna all'elenco degli agenti" });
    expect(clickLink(backLink)).toBe(true);
    expect(confirmSpy).not.toHaveBeenCalled();

    capturedRef.current?.selectProject('prj_01j5abcdefghjkmnpqrstvwxyz');
    expect(navigation.replace).not.toHaveBeenCalled();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    capturedRef.current?.selectProject('prj_01j5abcdefghjkmnpqrstvwxyz');
    expect(navigation.replace).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).filter(
        (request) => request.method === 'put',
      ),
    ).toHaveLength(1);
    confirmSpy.mockRestore();
  });

  it('ignores field edits while the save is pending and re-enables them afterwards', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes([delayedPutRoute()]) });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'nuovo-nome' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    const nameBox = screen.getByRole('textbox', { name: 'Nome' }) as HTMLInputElement;
    expect(nameBox).toBeDisabled();
    await user.type(nameBox, 'x');
    expect(nameBox).toHaveValue('nuovo-nome');

    await waitFor(() => {
      expect(nameBox).toBeEnabled();
    });
  });

  it('fires a single delete request and keeps the dialog closed to retries while pending', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        {
          method: 'delete',
          url: `/agents/${testAgentPrimary.id}`,
          status: 204,
          delayMs: 150,
        },
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    const dialog = screen.getByRole('dialog');
    const confirmButton = within(dialog).getByRole('button', { name: 'Elimina agente' });
    await user.click(confirmButton);
    await user.click(confirmButton);
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Annulla' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(
      requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).filter(
        (request) => request.method === 'delete',
      ),
    ).toHaveLength(1);
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/agents?'));
  });

  it('updates description, mode and model through their fields', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute({
          ...testAgentPrimary,
          description: 'Descrizione rinnovata.',
          mode: 'subagent',
          model: 'anthropic/claude-4',
        }),
      ]),
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Descrizione' }), {
      target: { value: 'Descrizione rinnovata.' },
    });
    await user.selectOptions(screen.getByRole('combobox', { name: 'Modalità' }), 'subagent');
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Modello' }),
      'anthropic/claude-4',
    );
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({
      description: 'Descrizione rinnovata.',
      mode: 'subagent',
      model: 'anthropic/claude-4',
    });
  });

  it('dismisses the save error alert', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        {
          method: 'put',
          url: `/agents/${testAgentPrimary.id}`,
          status: 422,
          data: {
            error: { type: 'validation_error', message: 'bad', details: { name: ['taken'] } },
          },
        },
      ]),
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'ricerca-mercato-2' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Dati non validi');

    await user.click(screen.getByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });
  });

  it('retries the detail read from the editor error state', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes(),
        { method: 'get', url: `/agents/${testAgentPrimary.id}`, status: 500, data: null },
        agentDetailRoute(testAgentPrimary),
      ],
    });
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Problema del server');

    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(await screen.findByText('Modifica agente')).toBeInTheDocument();
  });
});
