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
  testAgentDuplicateTools,
  testAgentEmptyLists,
  testAgentForbiddenConfig,
  testAgentPrimary,
  testAgentStringPermissions,
} from './agents-fixtures';
import type { Agent } from '@/lib/agents/schemas';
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

function putAgentRoute(agent: Agent, body: unknown): MockRoute {
  return {
    method: 'put',
    url: `/agents/${agent.id}`,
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
    .map((input) => (input as HTMLInputElement).value)
    .filter((value) => value !== '');
}

function promptField(): HTMLElement {
  return screen.getByLabelText('Prompt di sistema');
}

function modelField(): HTMLInputElement {
  return screen.getByRole('combobox', { name: 'Modello' }) as HTMLInputElement;
}

function toolsTrigger(): HTMLElement {
  return screen.getByLabelText('Strumenti integrati', { selector: 'button' });
}

function toolsPanel(): HTMLElement {
  return screen.getByRole('dialog', { name: 'Strumenti integrati' });
}

describe('AgentEditorPage edit mode', () => {
  it('loads the agent and prefills every visible tab without the config tab', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('ricerca-mercato');
    expect(screen.getByRole('textbox', { name: 'Descrizione' })).toHaveValue(
      'Agente orchestratore della ricerca.',
    );
    expect(screen.getByRole('combobox', { name: 'Modalità' })).toHaveValue('primary');
    expect(
      within(screen.getByRole('combobox', { name: 'Modalità' })).getByRole('option', {
        name: 'Orchestratore',
      }),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole('combobox', { name: 'Modalità' })).getByRole('option', {
        name: 'Sottoagente',
      }),
    ).toBeInTheDocument();
    expect(modelField()).toHaveValue('GPT-5 · openai/gpt-5');
    expect(screen.queryByRole('tab', { name: 'Configurazione' })).not.toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: 'Configurazione' })).not.toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    expect(promptField()).toHaveValue(testAgentPrimary.system_prompt);

    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));
    expect(screen.getByRole('tabpanel', { name: 'Strumenti' })).toBeInTheDocument();
    expect(screen.queryByRole('tabpanel', { name: 'Generale' })).not.toBeInTheDocument();
    expect(toolsTrigger()).toHaveTextContent('2 selezionati');
    await user.click(toolsTrigger());
    expect(within(toolsPanel()).getByRole('checkbox', { name: 'read' })).toBeChecked();
    expect(within(toolsPanel()).getByRole('checkbox', { name: 'wiki_search' })).toBeChecked();
    expect(
      within(toolsPanel()).queryByRole('checkbox', { name: 'send_email' }),
    ).not.toBeInTheDocument();
  });

  it('keeps the json and client tool name fields at a 16px base font for mobile zoom safety', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const permissions = screen.getByRole('textbox', { name: 'Permessi' });
    expect(permissions.className).toMatch(/(?:^|\s)text-base(?:\s|$)/);
    expect(permissions.className).toContain('sm:text-sm');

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
    expect(screen.getByRole('tab', { name: 'Permessi' })).toHaveFocus();

    fireEvent.keyDown(tablist, { key: 'Home' });
    expect(screen.getByRole('tab', { name: 'Generale' })).toHaveFocus();
  });

  it('offers llm models with name and id, keeps the out-of-catalog model and excludes team entries', async () => {
    const user = userEvent.setup();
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

    expect(modelField()).toHaveValue('openai/gpt-5 (fuori catalogo)');
    await user.click(modelField());
    const options = within(screen.getByRole('listbox', { name: 'Modello' })).getAllByRole('option');
    expect(options.map((option) => option.textContent)).toEqual([
      'Predefinito (assegnato dal sistema)',
      'openai/gpt-5 (fuori catalogo)',
      'other/model (deprecato)',
    ]);

    await user.click(
      within(screen.getByRole('listbox', { name: 'Modello' })).getByRole('option', {
        name: 'other/model (deprecato)',
      }),
    );
    await user.click(modelField());
    expect(
      within(screen.getByRole('listbox', { name: 'Modello' })).getByRole('option', {
        name: 'openai/gpt-5 (fuori catalogo)',
      }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('option', { name: /team_crm/ })).not.toBeInTheDocument();
  });

  it('shows the estimate only for the selected catalog model that supplies it', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes().map((route) =>
          route.url === '/models'
            ? {
                ...route,
                data: {
                  object: 'list',
                  data: [
                    {
                      id: testAgentPrimary.model,
                      object: 'model',
                      type: 'llm',
                      cost_estimate: {
                        currency: 'EUR',
                        aggregate: { status: 'insufficient_data' },
                        by_reasoning: {},
                      },
                    },
                    { id: 'vendor/without-estimate', object: 'model', type: 'llm' },
                  ],
                  defaults: {},
                },
              }
            : route,
        ),
        agentDetailRoute(testAgentPrimary),
      ],
    });

    const card = await screen.findByRole('region', { name: 'Costo stimato per richiesta' });
    expect(within(card).getByRole('status')).toHaveTextContent('Dati insufficienti');

    await user.click(modelField());
    await user.click(
      within(screen.getByRole('listbox', { name: 'Modello' })).getByRole('option', {
        name: 'vendor/without-estimate',
      }),
    );
    expect(screen.queryByRole('region', { name: 'Costo stimato per richiesta' })).toBeNull();
  });

  it('saves only the changed prompt without touching the model or the config', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute(testAgentPrimary, { ...testAgentPrimary, system_prompt: 'Prompt nuovo.' }),
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(promptField(), { target: { value: 'Prompt nuovo.' } });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ system_prompt: 'Prompt nuovo.' });
    expect(put?.data).not.toHaveProperty('config');
    expect(headerValue(put?.headers ?? {}, 'X-Envai-Project-Id')).toBe(
      'prj_01j5abcdefghjkmnpqrstvwxyz',
    );
  });

  it('keeps the editor usable when the model catalog is unavailable', async () => {
    const user = userEvent.setup();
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
    expect(modelField()).toHaveValue('openai/gpt-5 (fuori catalogo)');
    await user.click(modelField());
    expect(
      within(screen.getByRole('listbox', { name: 'Modello' })).getAllByRole('option'),
    ).toHaveLength(2);

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'ancora-modificabile' },
    });
    expect(screen.getByRole('textbox', { name: 'Nome' })).toHaveValue('ancora-modificabile');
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
    fireEvent.change(promptField(), { target: { value: 'Prompt nuovo.' } });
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
      routes: editorRoutes([
        putAgentRoute(testAgentPrimary, { ...testAgentPrimary, name: 'ricerca-mercato-2' }),
      ]),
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

  it('blocks a loaded agent whose config contains the forbidden max_tokens key without a request', async () => {
    const user = userEvent.setup();
    navigation.searchParams = new URLSearchParams(`agent=${testAgentForbiddenConfig.id}`);
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentForbiddenConfig] }),
        agentDetailRoute(testAgentForbiddenConfig),
      ],
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Correggi i campi evidenziati prima di salvare.',
    );
    expect(
      screen.getByText('La configurazione non può contenere la chiave max_tokens.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('tabpanel', { name: 'Generale' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Configurazione' })).not.toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentForbiddenConfig.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('sends permission flips from the switches in the update body', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute(testAgentPrimary, {
          ...testAgentPrimary,
          can_write_knowledge: false,
          can_write_skills: true,
        }),
      ]),
    });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    await user.click(screen.getByRole('switch', { name: 'Può scrivere la wiki' }));
    await user.click(screen.getByRole('switch', { name: 'Può scrivere le skill' }));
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

  it('edits the title permission without altering other permission keys or agent fields', async () => {
    const user = userEvent.setup();
    const permissions = { ...testAgentPrimary.permissions, set_chat_title: false };
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([putAgentRoute(testAgentPrimary, { ...testAgentPrimary, permissions })]),
    });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const control = screen.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    expect(control).toBeChecked();
    await user.click(control);
    expect(control).not.toBeChecked();
    expect(
      JSON.parse((screen.getByRole('textbox', { name: 'Permessi' }) as HTMLTextAreaElement).value),
    ).toEqual(permissions);
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));
    await waitFor(() => {
      expect(
        requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
          (request) => request.method === 'put',
        )?.data,
      ).toEqual({ permissions });
    });
  });

  it('synchronizes the switch with direct JSON changes without destroying invalid or opaque data', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const control = screen.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    const raw = screen.getByRole('textbox', { name: 'Permessi' });
    fireEvent.change(raw, { target: { value: '{"set_chat_title":false,"read":true}' } });
    expect(control).not.toBeChecked();
    await user.click(control);
    expect(control).toBeChecked();
    expect(JSON.parse((raw as HTMLTextAreaElement).value)).toEqual({
      read: true,
      set_chat_title: true,
    });
    for (const value of ['{broken', '["opaque"]']) {
      fireEvent.change(raw, { target: { value } });
      expect(control).toBeDisabled();
      if (value === '["opaque"]') expect(control).toBeChecked();
      await user.click(control);
      expect(raw).toHaveValue(value);
    }
    fireEvent.change(raw, { target: { value: '{"set_chat_title":"false","read":true}' } });
    expect(control).toBeEnabled();
    expect(control).toBeChecked();
    await user.click(control);
    expect(JSON.parse((raw as HTMLTextAreaElement).value)).toEqual({
      set_chat_title: false,
      read: true,
    });
    fireEvent.change(raw, { target: { value: '{}' } });
    expect(control).toBeEnabled();
    expect(control).toBeChecked();
  });

  it('disables title inference for a child while retaining its stored preference when mode changes back', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Modalità' }), 'subagent');
    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const control = screen.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    expect(control).toBeDisabled();
    expect(control).not.toBeChecked();
    expect(control).toHaveAccessibleDescription(
      "Il titolo automatico è riservato all'orchestratore principale, non ai sottoagenti.",
    );
    expect(
      JSON.parse((screen.getByRole('textbox', { name: 'Permessi' }) as HTMLTextAreaElement).value),
    ).toEqual(testAgentPrimary.permissions);
    await user.click(screen.getByRole('tab', { name: 'Generale' }));
    await user.selectOptions(screen.getByRole('combobox', { name: 'Modalità' }), 'primary');
    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const restored = screen.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    expect(restored).toBeEnabled();
    expect(restored).toBeChecked();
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

describe('AgentEditorPage general section', () => {
  it('orders name, mode, model and description without general helper hints', async () => {
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    const nameField = screen.getByRole('textbox', { name: 'Nome' });
    const modeField = screen.getByRole('combobox', { name: 'Modalità' });
    const model = modelField();
    const descriptionField = screen.getByRole('textbox', { name: 'Descrizione' });

    expect(
      nameField.compareDocumentPosition(modeField) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      modeField.compareDocumentPosition(model) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      model.compareDocumentPosition(descriptionField) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    expect(
      screen.queryByText('Obbligatorio. Nome univoco nel progetto, fino a 255 caratteri.'),
    ).not.toBeInTheDocument();
    expect(screen.queryByText('Facoltativa, fino a 65535 caratteri.')).not.toBeInTheDocument();
    expect(
      screen.queryByText('I team richiedono un orchestratore con modalità principale.'),
    ).not.toBeInTheDocument();
  });

  it('does not send the stored config on an unrelated edit', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute(testAgentPrimary, { ...testAgentPrimary, name: 'rinominato' }),
      ]),
    });
    await screen.findByText('Modifica agente');

    fireEvent.change(screen.getByRole('textbox', { name: 'Nome' }), {
      target: { value: 'rinominato' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentPrimary.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ name: 'rinominato' });
    expect(put?.data).not.toHaveProperty('config');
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
    fireEvent.change(promptField(), { target: { value: 'Prompt del nuovo agente.' } });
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

  it('can explicitly disable automatic titles on creation from the empty-array default', async () => {
    const user = userEvent.setup();
    const { requests } = createView();
    await screen.findByText('Nuovo agente');
    await user.type(screen.getByRole('textbox', { name: 'Nome' }), 'nuovo-agente');
    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(promptField(), { target: { value: 'Prompt del nuovo agente.' } });
    await user.click(screen.getByRole('tab', { name: 'Permessi' }));
    const control = screen.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    expect(control).toBeChecked();
    await user.click(control);
    expect(control).not.toBeChecked();
    await user.click(screen.getByRole('button', { name: 'Crea agente' }));
    await waitFor(() => {
      expect(
        requestsToUrl(requests, '/agents').find((request) => request.method === 'post')?.data,
      ).toMatchObject({ permissions: { set_chat_title: false }, name: 'nuovo-agente' });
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
  it('selects builtin tools from the multi checkbox dropdown without server suggestion cards', async () => {
    const user = userEvent.setup();
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: editorRoutes([
        putAgentRoute(testAgentPrimary, {
          ...testAgentPrimary,
          tools_enabled: [...testAgentPrimary.tools_enabled, { name: 'cron' }],
        }),
      ]),
    });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));

    expect(screen.queryByText('Strumenti server disponibili')).not.toBeInTheDocument();
    expect(
      screen.getByText(
        "Strumenti della piattaforma selezionati per l'agente. La selezione non sostituisce i permessi e la modalità dell'agente: le capacità effettive dipendono da quelli.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Aggiungi lo strumento cron' }),
    ).not.toBeInTheDocument();

    await user.click(toolsTrigger());
    expect(within(toolsPanel()).getAllByRole('checkbox').length).toBeGreaterThanOrEqual(2);
    expect(within(toolsPanel()).getByRole('checkbox', { name: 'cron' })).not.toBeChecked();
    await user.click(within(toolsPanel()).getByRole('checkbox', { name: 'cron' }));
    expect(toolsPanel()).toBeVisible();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Strumenti integrati' })).toBeNull();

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

  it('round-trips duplicated tool entries with their metadata without a dirty save', async () => {
    const user = userEvent.setup();
    navigation.searchParams = new URLSearchParams(`agent=${testAgentDuplicateTools.id}`);
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentDuplicateTools] }),
        agentDetailRoute(testAgentDuplicateTools),
      ],
    });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));

    await user.click(toolsTrigger());
    await user.click(within(toolsPanel()).getByRole('checkbox', { name: 'read' }));
    await user.click(within(toolsPanel()).getByRole('checkbox', { name: 'read' }));
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(await screen.findByText('Nessuna modifica da salvare.')).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/agents/${testAgentDuplicateTools.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('keeps unknown saved tool names removable while preserving the other entries', async () => {
    const user = userEvent.setup();
    navigation.searchParams = new URLSearchParams(`agent=${testAgentDuplicateTools.id}`);
    const { requests } = renderAgentsView(<AgentsView />, {
      routes: [
        ...agentsRoutes({ agents: [testAgentDuplicateTools] }),
        agentDetailRoute(testAgentDuplicateTools),
        putAgentRoute(testAgentDuplicateTools, {
          ...testAgentDuplicateTools,
          tools_enabled: [
            { name: 'read' },
            { name: 'read', extra: 1 },
            { name: 'legacy_tool', source: 'legacy' },
          ],
        }),
      ],
    });
    await screen.findByText('Modifica agente');
    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));

    await user.click(toolsTrigger());
    expect(within(toolsPanel()).getByRole('checkbox', { name: 'legacy_tool' })).toBeChecked();
    await user.click(within(toolsPanel()).getByRole('checkbox', { name: 'wiki_search' }));
    expect(within(toolsPanel()).getByRole('checkbox', { name: 'wiki_search' })).not.toBeChecked();
    await user.keyboard('{Escape}');

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled(),
    );
    const update = requestsToUrl(requests, `/agents/${testAgentDuplicateTools.id}`).find(
      (request) => request.method === 'put',
    );
    expect(update?.data).toEqual({
      tools_enabled: [
        { name: 'read' },
        { name: 'read', extra: 1 },
        { name: 'legacy_tool', source: 'legacy' },
      ],
    });
  });

  it('adds suggested client tools and manual entries, and removes entries', async () => {
    const user = userEvent.setup();
    renderAgentsView(<AgentsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica agente');

    await user.click(screen.getByRole('tab', { name: 'Strumenti' }));
    expect(toolNameValues()).toEqual(['send_email']);
    expect(toolNameValues()).not.toContain('lookup_order');

    await user.click(screen.getByRole('button', { name: 'Aggiungi lo strumento lookup_order' }));
    expect(toolNameValues()).toContain('lookup_order');
    expect(
      screen.queryByRole('button', { name: 'Aggiungi lo strumento send_email' }),
    ).not.toBeInTheDocument();

    const addInput = screen.getByPlaceholderText('Nome del nuovo strumento');
    const addForm = addInput.closest('form');
    await user.type(addInput, 'execute');
    await user.click(within(addForm as HTMLElement).getByRole('button', { name: 'Aggiungi' }));
    expect(toolNameValues()).toContain('execute');

    await user.click(screen.getByRole('button', { name: 'Rimuovi lo strumento send_email' }));
    expect(toolNameValues()).not.toContain('send_email');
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

    await user.click(screen.getByRole('tab', { name: 'Istruzioni' }));
    fireEvent.change(promptField(), { target: { value: 'Prompt nuovo.' } });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/agents/${testAgentEmptyLists.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ system_prompt: 'Prompt nuovo.' });
    expect(put?.data).not.toHaveProperty('config');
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
    expect(modelField()).toBeDisabled();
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
        putAgentRoute(testAgentPrimary, {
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
    await user.click(modelField());
    await user.type(modelField(), 'claude');
    await user.click(screen.getByRole('option', { name: 'anthropic/claude-4 (deprecato)' }));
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
