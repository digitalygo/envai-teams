import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { useEffect } from 'react';
import { TeamsView } from '@/components/teams/teams-view';
import { headerValue } from './mock-api';
import { setTenancyMock } from './helpers';
import {
  testAgentFourth,
  teamDetailRoute,
  teamsRoutes,
  testTeam,
  renderTeamsView,
  renderTeamsScoped,
  requestsToUrl,
  emptyTeam,
} from './teams-fixtures';
import { testAgentPrimary, testAgentSecondPrimary, testAgentSubagent } from './agents-fixtures';
import type { ProjectContextValue } from '@/lib/tenancy/project-context';
import { useProjectContext } from '@/lib/tenancy/project-context';
import type { MockRoute } from './mock-api';
import type { Team } from '@/lib/teams/schemas';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  prefetch: vi.fn(),
  back: vi.fn(),
  pathname: '/team',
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

function putTeamRoute(body: unknown): MockRoute {
  return {
    method: 'put',
    url: `/teams/${testTeam.id}`,
    status: 200,
    data: { data: body },
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.searchParams = new URLSearchParams('');
});

afterEach(() => {
  setTenancyMock();
  vi.restoreAllMocks();
});

describe('TeamsView list', () => {
  it('renders teams with resolved orchestrator names and member counts', async () => {
    renderTeamsView(<TeamsView />);

    await screen.findByText('team-ricerca');
    expect(screen.getByText('team-vuoto')).toBeInTheDocument();
    expect(screen.getAllByText('ricerca-mercato').length).toBeGreaterThan(0);
    expect(screen.getByText('2 membri')).toBeInTheDocument();
    expect(screen.getByText('Nessun membro')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('2 team');
    const testLink = screen.getByRole('link', { name: 'Prova team-ricerca' });
    expect(testLink).toHaveAttribute('href', expect.stringContaining('/team/test?'));
    expect(testLink).toHaveAttribute('href', expect.stringContaining(`team_id=${testTeam.id}`));
    expect(testLink).toHaveAttribute('href', expect.stringContaining('project='));
  });

  it('filters teams by name', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />);
    await screen.findByText('team-ricerca');

    await user.type(screen.getByRole('searchbox'), 'vuoto');
    expect(screen.queryByText('team-ricerca')).not.toBeInTheDocument();
    expect(screen.getByText('team-vuoto')).toBeInTheDocument();
  });

  it('shows the filtered and project empty states', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />);
    await screen.findByText('team-ricerca');

    await user.type(screen.getByRole('searchbox'), 'inesistente');
    expect(screen.getByText('Nessun team corrisponde alla ricerca')).toBeInTheDocument();
  });

  it('falls back to the orchestrator id when the agents list is unavailable', async () => {
    renderTeamsView(<TeamsView />, { routes: teamsRoutes({ withAgents: false }) });

    await screen.findByText('team-ricerca');
    expect(screen.getAllByText(testAgentPrimary.id).length).toBeGreaterThan(0);
  });

  it('shows the project empty state and navigates to the create editor', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, { routes: teamsRoutes({ teams: [] }) });

    await screen.findByText('Nessun team nel progetto');
    const createButtons = screen.getAllByRole('button', { name: 'Crea team' });
    await user.click(createButtons[0] as HTMLButtonElement);

    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/team?'));
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('team=new'));
  });

  it('deletes a team after confirmation', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: [...teamsRoutes(), { method: 'delete', url: `/teams/${emptyTeam.id}`, status: 204 }],
    });
    await screen.findByText('team-ricerca');

    await user.click(screen.getByRole('button', { name: 'Elimina il team team-vuoto' }));
    expect(screen.getByText('Eliminare il team?')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Elimina team' }));

    await waitFor(() => {
      expect(screen.queryByText('team-vuoto')).not.toBeInTheDocument();
    });
    const del = requestsToUrl(requests, `/teams/${emptyTeam.id}`).find(
      (request) => request.method === 'delete',
    );
    expect(headerValue(del?.headers ?? {}, 'X-Envai-Project-Id')).toBe(
      'prj_01j5abcdefghjkmnpqrstvwxyz',
    );
  });

  it('shows a conflict alert when the team deletion is rejected', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, {
      routes: [
        ...teamsRoutes(),
        {
          method: 'delete',
          url: `/teams/${testTeam.id}`,
          status: 409,
          data: { error: { type: 'conflict', message: 'chats' } },
        },
      ],
    });
    await screen.findByText('team-ricerca');

    await user.click(screen.getByRole('button', { name: 'Elimina il team team-ricerca' }));
    await user.click(screen.getByRole('button', { name: 'Elimina team' }));

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Conflitto di stato');
    expect(screen.getByText('team-ricerca')).toBeInTheDocument();
  });
});

describe('TeamEditorPage edit mode', () => {
  function editorRoutes(extra: MockRoute[] = []) {
    return [...teamsRoutes(), teamDetailRoute(testTeam), ...extra];
  }

  beforeEach(() => {
    navigation.searchParams = new URLSearchParams(`team=${testTeam.id}`);
  });

  it('guards test-chat navigation when the saved team has unsaved edits', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');
    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'Unsaved name' } });
    const testLink = screen.getByRole('link', { name: 'Prova team' });
    expect(testLink).toHaveAttribute('href', expect.stringContaining(`team_id=${testTeam.id}`));
    expect(clickLink(testLink)).toBe(true);
    expect(confirm).toHaveBeenCalledOnce();
    confirm.mockReturnValue(true);
    expect(clickLink(testLink)).toBe(false);
  });

  it('loads the team with diagram, members and roles', async () => {
    renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    expect(screen.getByLabelText('Nome')).toHaveValue('team-ricerca');
    const diagram = screen.getByRole('region', { name: 'Composizione del team' });
    expect(diagram).toHaveTextContent('ricerca-mercato');
    expect(diagram).toHaveTextContent('bozze-testo');
    expect(diagram).toHaveTextContent('scrittore');

    const orchestratorSelect = screen.getByLabelText('Orchestratore');
    expect(orchestratorSelect).toHaveValue(testAgentPrimary.id);
    const options = Array.from((orchestratorSelect as HTMLSelectElement).options).map(
      (option) => option.value,
    );
    expect(options).toEqual(['', testAgentPrimary.id]);
    expect(screen.getAllByLabelText('Ruolo')).toHaveLength(2);
  });

  it('adds an available member with a role and prevents duplicates or the orchestrator', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    const addSelect = screen.getByLabelText('Aggiungi membro') as HTMLSelectElement;
    const options = Array.from(addSelect.options).map((option) => option.value);
    expect(options).toEqual(['', testAgentFourth.id]);

    await user.selectOptions(addSelect, testAgentFourth.id);
    expect(screen.getAllByLabelText('Ruolo')).toHaveLength(3);
    expect(
      screen.getByRole('button', { name: 'Rimuovi il membro traduzione-en' }),
    ).toBeInTheDocument();

    await user.type(
      screen.getByLabelText('Ruolo', {
        selector: '#team-member-role-agt_01j5agentfourth0000000000d',
      }),
      'traduttore',
    );
    const diagram = screen.getByRole('region', { name: 'Composizione del team' });
    expect(diagram).toHaveTextContent('traduzione-en');
    expect(diagram).toHaveTextContent('traduttore');
  });

  it('reorders members with accessible buttons and saves the new order', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: editorRoutes([
        putTeamRoute({ ...testTeam, members: [...testTeam.members].reverse() }),
      ]),
    });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Sposta il membro bozze-testo giù' }));
    const diagram = screen.getByRole('region', { name: 'Composizione del team' });
    const items = within(diagram).getAllByRole('listitem');
    expect(items[1]).toHaveTextContent('revisione-legale');
    expect(items[2]).toHaveTextContent('bozze-testo');

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(navigation.push).not.toHaveBeenCalled();
    });
    const put = requestsToUrl(requests, `/teams/${testTeam.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({
      members: [
        { agent_definition_id: testTeam.members[1]?.agent_definition_id, role: null },
        { agent_definition_id: testTeam.members[0]?.agent_definition_id, role: 'scrittore' },
      ],
    });
  });

  it('removes a member and saves', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: editorRoutes([putTeamRoute({ ...testTeam, members: testTeam.members.slice(0, 1) })]),
    });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Rimuovi il membro revisione-legale' }));
    expect(screen.getAllByLabelText('Ruolo')).toHaveLength(1);

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));
    const put = requestsToUrl(requests, `/teams/${testTeam.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({
      members: [
        { agent_definition_id: testTeam.members[0]?.agent_definition_id, role: 'scrittore' },
      ],
    });
  });

  it('reports no changes and skips the request when nothing changed', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(await screen.findByText('Nessuna modifica da salvare.')).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/teams/${testTeam.id}`).some((request) => request.method === 'put'),
    ).toBe(false);
  });

  it('blocks submit without a name', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    await user.clear(screen.getByLabelText('Nome'));
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(screen.getByText('Inserisci un nome per il team.')).toBeInTheDocument();
    expect(
      requestsToUrl(requests, `/teams/${testTeam.id}`).some((request) => request.method === 'put'),
    ).toBe(false);
  });

  it('asks for confirmation before leaving with unsaved changes', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    await user.type(screen.getByLabelText('Nome'), '2');
    await user.click(screen.getByRole('button', { name: 'Annulla' }));

    expect(confirmSpy).toHaveBeenCalledWith(
      "Le modifiche non salvate andranno perse. Vuoi lasciare l'editor?",
    );
    expect(navigation.push).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    await user.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/team?'));
  });

  it('shows the orchestrator fallback option when it is outside the primary list', async () => {
    navigation.searchParams = new URLSearchParams(`team=${testTeam.id}`);
    renderTeamsView(<TeamsView />, {
      routes: [...teamsRoutes({ agents: [testAgentFourth] }), teamDetailRoute(testTeam)],
    });
    await screen.findByText('Modifica team');

    const select = screen.getByRole('combobox', { name: 'Orchestratore' }) as HTMLSelectElement;
    const labels = Array.from(select.options).map((option) => option.textContent);
    expect(labels).toEqual(['Seleziona un orchestratore', "Orchestratore non nell'elenco"]);
    expect(select).toHaveValue(testAgentPrimary.id);
  });

  it('deletes the team from the editor and returns to the list', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: editorRoutes([{ method: 'delete', url: `/teams/${testTeam.id}`, status: 204 }]),
    });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    await user.click(screen.getByRole('button', { name: 'Elimina team' }));

    await waitFor(() => {
      expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/team?'));
    });
    expect(
      requestsToUrl(requests, `/teams/${testTeam.id}`).some(
        (request) => request.method === 'delete',
      ),
    ).toBe(true);
  });

  it('shows a conflict alert when the editor delete is rejected', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, {
      routes: [
        ...teamsRoutes(),
        teamDetailRoute(testTeam),
        {
          method: 'delete',
          url: `/teams/${testTeam.id}`,
          status: 409,
          data: { error: { type: 'conflict', message: 'chats' } },
        },
      ],
    });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    await user.click(screen.getByRole('button', { name: 'Elimina team' }));

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Conflitto di stato');

    await user.click(screen.getByRole('button', { name: 'Chiudi' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });
  });

  it('shows an empty team without members', async () => {
    navigation.searchParams = new URLSearchParams(`team=${emptyTeam.id}`);
    renderTeamsView(<TeamsView />, {
      routes: [...teamsRoutes(), teamDetailRoute(emptyTeam)],
    });
    await screen.findByText('Modifica team');

    expect(
      screen.getByText('Nessun membro. Il team può funzionare anche con il solo orchestratore.'),
    ).toBeInTheDocument();
  });
});

describe('TeamEditorPage create mode', () => {
  function createView() {
    navigation.searchParams = new URLSearchParams('team=new');
    return renderTeamsView(<TeamsView />, {
      routes: [
        ...teamsRoutes(),
        { method: 'post', url: '/teams', status: 201, data: { data: testTeam } },
      ],
    });
  }

  it('creates a team with orchestrator and members in order', async () => {
    const user = userEvent.setup();
    const { requests } = createView();
    await screen.findByText('Nuovo team');

    await user.type(screen.getByLabelText('Nome'), 'team-nuovo');
    await user.selectOptions(screen.getByLabelText('Orchestratore'), testAgentPrimary.id);
    await user.selectOptions(screen.getByLabelText('Aggiungi membro'), testAgentFourth.id);
    await user.click(screen.getByRole('button', { name: 'Crea team' }));

    await waitFor(() => {
      expect(navigation.replace).toHaveBeenCalledWith(
        expect.stringMatching(/^\/team\?company=[^&]+&project=[^&]+$/),
      );
    });
    const post = requestsToUrl(requests, '/teams').find((request) => request.method === 'post');
    expect(post?.data).toEqual({
      name: 'team-nuovo',
      description: null,
      orchestrator_id: testAgentPrimary.id,
      members: [{ agent_definition_id: testAgentFourth.id, role: null }],
    });
  });

  it('blocks create submission without an orchestrator', async () => {
    const user = userEvent.setup();
    const { requests } = createView();
    await screen.findByText('Nuovo team');

    await user.type(screen.getByLabelText('Nome'), 'team-nuovo');
    await user.click(screen.getByRole('button', { name: 'Crea team' }));

    expect(screen.getByText("Seleziona l'agente orchestratore.")).toBeInTheDocument();
    expect(requestsToUrl(requests, '/teams').some((request) => request.method === 'post')).toBe(
      false,
    );
  });
});

describe('TeamEditorPage orchestrator member conflict', () => {
  const teamPrimaryMember: Team = {
    ...testTeam,
    id: 'team_01j5teamprimarymem00c',
    name: 'team-doppio-primario',
    orchestrator_id: testAgentPrimary.id,
    members: [
      {
        agent_definition_id: testAgentSecondPrimary.id,
        name: testAgentSecondPrimary.name,
        position: 0,
        role: null,
      },
    ],
  };

  function conflictRoutes(extra: MockRoute[] = []): MockRoute[] {
    return [
      ...teamsRoutes({
        teams: [teamPrimaryMember],
        agents: [testAgentPrimary, testAgentSecondPrimary, testAgentSubagent, testAgentFourth],
      }),
      teamDetailRoute(teamPrimaryMember),
      ...extra,
    ];
  }

  beforeEach(() => {
    navigation.searchParams = new URLSearchParams(`team=${teamPrimaryMember.id}`);
  });

  it('shows the inline conflict when the orchestrator becomes a member and blocks the save', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, { routes: conflictRoutes() });
    await screen.findByText('Modifica team');

    await user.selectOptions(screen.getByLabelText('Orchestratore'), testAgentSecondPrimary.id);

    expect(
      screen.getByText(
        "L'orchestratore non può essere anche un membro del team. Rimuovilo dai membri o scegli un altro orchestratore.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Rimuovi il membro pianificazione' }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(
      requestsToUrl(requests, `/teams/${teamPrimaryMember.id}`).some(
        (request) => request.method === 'put',
      ),
    ).toBe(false);
  });

  it('saves the resolved composition without a position payload', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: conflictRoutes([
        {
          method: 'put',
          url: `/teams/${teamPrimaryMember.id}`,
          status: 200,
          data: {
            data: {
              ...teamPrimaryMember,
              orchestrator_id: testAgentSecondPrimary.id,
              members: [],
            },
          },
        },
      ]),
    });
    await screen.findByText('Modifica team');

    await user.selectOptions(screen.getByLabelText('Orchestratore'), testAgentSecondPrimary.id);
    await user.click(screen.getByRole('button', { name: 'Rimuovi il membro pianificazione' }));
    expect(
      screen.queryByText(
        "L'orchestratore non può essere anche un membro del team. Rimuovilo dai membri o scegli un altro orchestratore.",
      ),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/teams/${teamPrimaryMember.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({
      orchestrator_id: testAgentSecondPrimary.id,
      members: [],
    });
    expect(JSON.stringify(put?.data)).not.toContain('position');
  });
});

describe('TeamEditorPage cached navigation', () => {
  const teamB: Team = { ...emptyTeam, id: 'team_01j5teamtwo000000000c', name: 'team-secondo' };

  it('remounts the form per resource so team B never inherits the draft of team A', async () => {
    navigation.searchParams = new URLSearchParams(`team=${testTeam.id}`);
    const { rerenderTeams } = renderTeamsScoped(<TeamsView />, {
      routes: [
        ...teamsRoutes({ teams: [testTeam, teamB] }),
        teamDetailRoute(testTeam),
        teamDetailRoute(teamB),
      ],
    });
    await screen.findByText('Modifica team');

    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'bozza-team' } });
    expect(screen.getByLabelText('Nome')).toHaveValue('bozza-team');

    navigation.searchParams = new URLSearchParams(`team=${teamB.id}`);
    rerenderTeams(<TeamsView />);
    await screen.findByText(teamB.id);
    expect(screen.getByLabelText('Nome')).toHaveValue('team-secondo');

    navigation.searchParams = new URLSearchParams(`team=${testTeam.id}`);
    rerenderTeams(<TeamsView />);
    await screen.findByText(testTeam.id);
    expect(screen.getByLabelText('Nome')).toHaveValue('team-ricerca');
  });
});

describe('TeamEditorPage leave and pending guards', () => {
  function delayedPutRoute(): MockRoute {
    return {
      method: 'put',
      url: `/teams/${testTeam.id}`,
      status: 200,
      delayMs: 150,
      data: { data: testTeam },
    };
  }

  function editorRoutes(extra: MockRoute[] = []): MockRoute[] {
    return [...teamsRoutes(), teamDetailRoute(testTeam), ...extra];
  }

  beforeEach(() => {
    navigation.searchParams = new URLSearchParams(`team=${testTeam.id}`);
  });

  it('guards the header back link through the shared registry on decline and accept', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    renderTeamsView(<TeamsView />, { routes: editorRoutes() });
    await screen.findByText('Modifica team');

    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'cambiato' } });
    const backLink = screen.getByRole('link', { name: "Torna all'elenco dei team" });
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
    const { requests } = renderTeamsView(
      <>
        <TeamsView />
        <ContextProbe capturedRef={capturedRef} />
      </>,
      { routes: editorRoutes([delayedPutRoute()]) },
    );
    await screen.findByText('Modifica team');
    navigation.replace.mockClear();

    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'nuovo-nome' } });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Annulla' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Elimina' })).toBeDisabled();
    const backLink = screen.getByRole('link', { name: "Torna all'elenco dei team" });
    expect(clickLink(backLink)).toBe(true);
    expect(confirmSpy).not.toHaveBeenCalled();

    capturedRef.current?.selectProject('prj_01j5abcdefghjkmnpqrstvwxyz');
    expect(navigation.replace).not.toHaveBeenCalled();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    capturedRef.current?.selectProject('prj_01j5abcdefghjkmnpqrstvwxyz');
    expect(navigation.replace).toHaveBeenCalledWith(expect.stringContaining('/team?'));
    expect(
      requestsToUrl(requests, `/teams/${testTeam.id}`).filter(
        (request) => request.method === 'put',
      ),
    ).toHaveLength(1);
    confirmSpy.mockRestore();
  });

  it('ignores field edits while the save is pending and re-enables them afterwards', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, { routes: editorRoutes([delayedPutRoute()]) });
    await screen.findByText('Modifica team');

    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'nuovo-nome' } });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    const nameBox = screen.getByLabelText('Nome') as HTMLInputElement;
    expect(nameBox).toBeDisabled();
    await user.type(nameBox, 'x');
    expect(nameBox).toHaveValue('nuovo-nome');

    await waitFor(() => {
      expect(nameBox).toBeEnabled();
    });
  });

  it('fires a single delete request and keeps the dialog closed to retries while pending', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: editorRoutes([
        {
          method: 'delete',
          url: `/teams/${testTeam.id}`,
          status: 204,
          delayMs: 150,
        },
      ]),
    });
    await screen.findByText('Modifica team');

    await user.click(screen.getByRole('button', { name: 'Elimina' }));
    const dialog = screen.getByRole('dialog');
    const confirmButton = within(dialog).getByRole('button', { name: 'Elimina team' });
    await user.click(confirmButton);
    await user.click(confirmButton);
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Annulla' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(
      requestsToUrl(requests, `/teams/${testTeam.id}`).filter(
        (request) => request.method === 'delete',
      ),
    ).toHaveLength(1);
    expect(navigation.push).toHaveBeenCalledWith(expect.stringContaining('/team?'));
  });

  it('updates the description through its field', async () => {
    const user = userEvent.setup();
    const { requests } = renderTeamsView(<TeamsView />, {
      routes: editorRoutes([
        {
          method: 'put',
          url: `/teams/${testTeam.id}`,
          status: 200,
          data: { data: { ...testTeam, description: 'Descrizione rinnovata.' } },
        },
      ]),
    });
    await screen.findByText('Modifica team');

    fireEvent.change(screen.getByLabelText('Descrizione'), {
      target: { value: 'Descrizione rinnovata.' },
    });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    });
    const put = requestsToUrl(requests, `/teams/${testTeam.id}`).find(
      (request) => request.method === 'put',
    );
    expect(put?.data).toEqual({ description: 'Descrizione rinnovata.' });
  });

  it('dismisses the save error alert', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, {
      routes: editorRoutes([
        {
          method: 'put',
          url: `/teams/${testTeam.id}`,
          status: 422,
          data: {
            error: { type: 'validation_error', message: 'bad', details: { name: ['taken'] } },
          },
        },
      ]),
    });
    await screen.findByText('Modifica team');

    fireEvent.change(screen.getByLabelText('Nome'), { target: { value: 'team-ricerca-2' } });
    await user.click(screen.getByRole('button', { name: 'Salva modifiche' }));
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Dati non validi');

    await user.click(screen.getByRole('button', { name: 'Chiudi avviso' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });
  });

  it('retries the detail read from the editor error state', async () => {
    const user = userEvent.setup();
    renderTeamsView(<TeamsView />, {
      routes: [
        ...teamsRoutes(),
        { method: 'get', url: `/teams/${testTeam.id}`, status: 500, data: null },
        teamDetailRoute(testTeam),
      ],
    });
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Problema del server');

    await user.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(await screen.findByText('Modifica team')).toBeInTheDocument();
  });
});
