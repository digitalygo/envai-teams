import { afterEach, describe, expect, it } from 'vitest';
import {
  availableMemberIds,
  emptyTeamFormState,
  isTeamFormDirty,
  moveMember,
  removeMember,
  teamCreatePayload,
  teamFormIssues,
  teamFormStateFromTeam,
  teamUpdatePayload,
} from '@/lib/teams/team-form-state';
import { setTenancyMock } from './helpers';
import {
  testAgentPrimary,
  testAgentSecondPrimary,
  testAgentSubagent,
  testAgentThird,
} from './agents-fixtures';
import { testAgentFourth, testTeam } from './teams-fixtures';

afterEach(() => {
  setTenancyMock();
});

const agents = [testAgentPrimary, testAgentSubagent, testAgentThird, testAgentFourth];

describe('teamFormStateFromTeam', () => {
  it('maps team fields and member drafts without position', () => {
    const state = teamFormStateFromTeam(testTeam);
    expect(state).toEqual({
      name: testTeam.name,
      description: testTeam.description,
      orchestratorId: testTeam.orchestrator_id,
      members: [
        { agentDefinitionId: testAgentSubagent.id, role: 'scrittore' },
        { agentDefinitionId: testAgentThird.id, role: '' },
      ],
    });
  });
});

describe('emptyTeamFormState', () => {
  it('starts empty and clean', () => {
    expect(emptyTeamFormState()).toEqual({
      name: '',
      description: '',
      orchestratorId: '',
      members: [],
    });
    expect(isTeamFormDirty(emptyTeamFormState(), emptyTeamFormState())).toBe(false);
  });
});

describe('isTeamFormDirty', () => {
  it('detects member reorder as a change', () => {
    const initial = teamFormStateFromTeam(testTeam);
    const reordered = {
      ...initial,
      members: [
        initial.members[1] as (typeof initial.members)[number],
        initial.members[0] as (typeof initial.members)[number],
      ],
    };
    expect(isTeamFormDirty(reordered, initial)).toBe(true);
  });

  it('detects role and orchestrator changes', () => {
    const initial = teamFormStateFromTeam(testTeam);
    expect(isTeamFormDirty({ ...initial, description: '' }, initial)).toBe(true);
    expect(isTeamFormDirty({ ...initial, orchestratorId: testAgentFourth.id }, initial)).toBe(true);
    expect(isTeamFormDirty(initial, initial)).toBe(false);
  });
});

describe('teamFormIssues', () => {
  it('requires name and orchestrator', () => {
    expect(teamFormIssues(emptyTeamFormState())).toEqual(['nameRequired', 'orchestratorRequired']);
  });

  it('accepts a complete state', () => {
    expect(teamFormIssues(teamFormStateFromTeam(testTeam))).toEqual([]);
  });

  it('flags an orchestrator that is also a member without dropping the membership', () => {
    const state = {
      ...teamFormStateFromTeam(testTeam),
      orchestratorId: testAgentSubagent.id,
    };
    expect(teamFormIssues(state)).toEqual(['orchestratorMemberConflict']);
    expect(state.members.map((member) => member.agentDefinitionId)).toEqual([
      testAgentSubagent.id,
      testAgentThird.id,
    ]);
  });

  it('flags duplicated members', () => {
    const state = {
      ...teamFormStateFromTeam(testTeam),
      members: [
        { agentDefinitionId: testAgentSubagent.id, role: 'primo' },
        { agentDefinitionId: testAgentSubagent.id, role: 'doppio' },
      ],
    };
    expect(teamFormIssues(state)).toEqual(['duplicateMembers']);
  });

  it('accepts a second primary agent as orchestrator when it is not a member', () => {
    const state = {
      ...teamFormStateFromTeam(testTeam),
      orchestratorId: testAgentSecondPrimary.id,
    };
    expect(teamFormIssues(state)).toEqual([]);
  });
});

describe('teamCreatePayload', () => {
  it('sends members in order with null roles and no position', () => {
    const state = teamFormStateFromTeam(testTeam);
    expect(teamCreatePayload(state)).toEqual({
      name: testTeam.name,
      description: testTeam.description,
      orchestrator_id: testTeam.orchestrator_id,
      members: [
        { agent_definition_id: testAgentSubagent.id, role: 'scrittore' },
        { agent_definition_id: testAgentThird.id, role: null },
      ],
    });
    const serialized = JSON.stringify(teamCreatePayload(state));
    expect(serialized).not.toContain('position');
  });

  it('sends null description when empty', () => {
    const payload = teamCreatePayload({
      ...emptyTeamFormState(),
      name: 'n',
      orchestratorId: testAgentPrimary.id,
    });
    expect(payload.description).toBeNull();
    expect(payload.members).toEqual([]);
  });
});

describe('teamUpdatePayload', () => {
  it('returns null when nothing changed', () => {
    expect(teamUpdatePayload(testTeam, teamFormStateFromTeam(testTeam))).toBeNull();
  });

  it('sends only the changed name', () => {
    const state = { ...teamFormStateFromTeam(testTeam), name: 'team-nuovo' };
    expect(teamUpdatePayload(testTeam, state)).toEqual({ name: 'team-nuovo' });
  });

  it('sends reordered members with roles', () => {
    const initial = teamFormStateFromTeam(testTeam);
    const state = {
      ...initial,
      members: [
        initial.members[1] as (typeof initial.members)[number],
        initial.members[0] as (typeof initial.members)[number],
      ],
    };
    expect(teamUpdatePayload(testTeam, state)).toEqual({
      members: [
        { agent_definition_id: testAgentThird.id, role: null },
        { agent_definition_id: testAgentSubagent.id, role: 'scrittore' },
      ],
    });
  });

  it('omits members when they are unchanged', () => {
    const state = { ...teamFormStateFromTeam(testTeam), description: 'nuova descrizione' };
    expect(teamUpdatePayload(testTeam, state)).toEqual({
      description: 'nuova descrizione',
    });
  });

  it('sends the orchestrator change and cleared description', () => {
    const state = {
      ...teamFormStateFromTeam(testTeam),
      orchestratorId: testAgentFourth.id,
      description: '',
    };
    expect(teamUpdatePayload(testTeam, state)).toEqual({
      description: null,
      orchestrator_id: testAgentFourth.id,
    });
  });
});

describe('availableMemberIds', () => {
  it('excludes the orchestrator and existing members', () => {
    expect(
      availableMemberIds(agents, testAgentPrimary.id, teamFormStateFromTeam(testTeam).members),
    ).toEqual([testAgentFourth.id]);
  });

  it('returns every agent except the orchestrator for an empty team', () => {
    expect(availableMemberIds(agents, testAgentPrimary.id, [])).toEqual([
      testAgentSubagent.id,
      testAgentThird.id,
      testAgentFourth.id,
    ]);
  });
});

describe('moveMember and removeMember', () => {
  it('moves members within bounds and ignores out-of-bounds moves', () => {
    const members = teamFormStateFromTeam(testTeam).members;
    const movedDown = moveMember(members, 0, 'down');
    expect(movedDown.map((member) => member.agentDefinitionId)).toEqual([
      testAgentThird.id,
      testAgentSubagent.id,
    ]);
    expect(moveMember(movedDown, 0, 'up')).toEqual(movedDown);
    expect(moveMember(movedDown, 1, 'down')).toEqual(movedDown);
  });

  it('removes a member by index', () => {
    const members = teamFormStateFromTeam(testTeam).members;
    expect(removeMember(members, 0)).toEqual([{ agentDefinitionId: testAgentThird.id, role: '' }]);
  });
});
