import type { Agent } from '@/lib/agents/schemas';
import type { Team } from './schemas';

export type TeamMemberDraft = {
  agentDefinitionId: string;
  role: string;
};

export type TeamFormState = {
  name: string;
  description: string;
  orchestratorId: string;
  members: TeamMemberDraft[];
};

export type TeamFormIssue =
  'nameRequired' | 'orchestratorRequired' | 'orchestratorMemberConflict' | 'duplicateMembers';

export type TeamRequestBody = Record<string, unknown>;

export function emptyTeamFormState(): TeamFormState {
  return {
    name: '',
    description: '',
    orchestratorId: '',
    members: [],
  };
}

export function teamMemberDrafts(team: Team): TeamMemberDraft[] {
  return team.members.map((member) => ({
    agentDefinitionId: member.agent_definition_id,
    role: member.role ?? '',
  }));
}

export function teamFormStateFromTeam(team: Team): TeamFormState {
  return {
    name: team.name,
    description: team.description ?? '',
    orchestratorId: team.orchestrator_id,
    members: teamMemberDrafts(team),
  };
}

function memberValue(members: readonly TeamMemberDraft[]): unknown {
  return members.map((member) => ({
    agent_definition_id: member.agentDefinitionId,
    role: member.role === '' ? null : member.role,
  }));
}

function formValue(state: TeamFormState): unknown {
  return {
    name: state.name,
    description: state.description,
    orchestratorId: state.orchestratorId,
    members: memberValue(state.members),
  };
}

export function isTeamFormDirty(state: TeamFormState, initial: TeamFormState): boolean {
  return JSON.stringify(formValue(state)) !== JSON.stringify(formValue(initial));
}

export function teamFormIssues(state: TeamFormState): TeamFormIssue[] {
  const issues: TeamFormIssue[] = [];
  if (state.name.trim() === '') {
    issues.push('nameRequired');
  }
  if (state.orchestratorId === '') {
    issues.push('orchestratorRequired');
  }
  if (
    state.orchestratorId !== '' &&
    state.members.some((member) => member.agentDefinitionId === state.orchestratorId)
  ) {
    issues.push('orchestratorMemberConflict');
  }
  const memberIds = state.members.map((member) => member.agentDefinitionId);
  if (new Set(memberIds).size !== memberIds.length) {
    issues.push('duplicateMembers');
  }
  return issues;
}

export function memberBody(draft: TeamMemberDraft): TeamRequestBody {
  return {
    agent_definition_id: draft.agentDefinitionId,
    role: draft.role === '' ? null : draft.role,
  };
}

export function teamCreatePayload(state: TeamFormState): TeamRequestBody {
  return {
    name: state.name,
    description: state.description === '' ? null : state.description,
    orchestrator_id: state.orchestratorId,
    members: state.members.map(memberBody),
  };
}

export function teamUpdatePayload(team: Team, state: TeamFormState): TeamRequestBody | null {
  const body: TeamRequestBody = {};
  const nextDescription = state.description === '' ? null : state.description;
  if (nextDescription !== (team.description ?? null)) {
    body.description = nextDescription;
  }
  if (state.name !== team.name) {
    body.name = state.name;
  }
  if (state.orchestratorId !== team.orchestrator_id) {
    body.orchestrator_id = state.orchestratorId;
  }
  if (
    JSON.stringify(memberValue(state.members)) !==
    JSON.stringify(memberValue(teamMemberDrafts(team)))
  ) {
    body.members = state.members.map(memberBody);
  }
  return Object.keys(body).length === 0 ? null : body;
}

export function availableMemberIds(
  agents: readonly Agent[],
  orchestratorId: string,
  members: readonly TeamMemberDraft[],
): string[] {
  const memberIds = new Set(members.map((member) => member.agentDefinitionId));
  return agents
    .filter((agent) => agent.id !== orchestratorId && !memberIds.has(agent.id))
    .map((agent) => agent.id);
}

export function moveMember(
  members: readonly TeamMemberDraft[],
  index: number,
  direction: 'up' | 'down',
): TeamMemberDraft[] {
  const target = direction === 'up' ? index - 1 : index + 1;
  if (index < 0 || index >= members.length || target < 0 || target >= members.length) {
    return [...members];
  }
  const next = [...members];
  const [moved] = next.splice(index, 1);
  next.splice(target, 0, moved as TeamMemberDraft);
  return next;
}

export function removeMember(
  members: readonly TeamMemberDraft[],
  index: number,
): TeamMemberDraft[] {
  return members.filter((_, position) => position !== index);
}
