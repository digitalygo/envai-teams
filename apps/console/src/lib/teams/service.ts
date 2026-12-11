import { z } from 'zod';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import { teamSchema, type Team } from './schemas';

export function teamsQueryKey(scope: TenancyScope) {
  return managementQueryKey(scope, 'teams');
}

export function teamQueryKey(scope: TenancyScope, teamId: string) {
  return managementQueryKey(scope, 'teams', teamId);
}

const teamListSchema = z.array(teamSchema);

const deletedResourceSchema = z.undefined();

export function listTeams(args: { projectId: string; signal?: AbortSignal }): Promise<Team[]> {
  return readResource({
    path: '/teams',
    projectId: args.projectId,
    signal: args.signal,
    schema: teamListSchema,
    envelope: 'wrapped',
  });
}

export function getTeam(args: {
  projectId: string;
  teamId: string;
  signal?: AbortSignal;
}): Promise<Team> {
  return readResource({
    path: `/teams/${encodeURIComponent(args.teamId)}`,
    projectId: args.projectId,
    signal: args.signal,
    schema: teamSchema,
    envelope: 'wrapped',
  });
}

export function createTeam(args: { projectId: string; body: unknown }): Promise<Team> {
  return mutateResource({
    method: 'post',
    path: '/teams',
    projectId: args.projectId,
    body: args.body,
    schema: teamSchema,
    envelope: 'wrapped',
  });
}

export function updateTeam(args: {
  projectId: string;
  teamId: string;
  body: unknown;
}): Promise<Team> {
  return mutateResource({
    method: 'put',
    path: `/teams/${encodeURIComponent(args.teamId)}`,
    projectId: args.projectId,
    body: args.body,
    schema: teamSchema,
    envelope: 'wrapped',
  });
}

export async function deleteTeam(args: { projectId: string; teamId: string }): Promise<void> {
  await mutateResource({
    method: 'delete',
    path: `/teams/${encodeURIComponent(args.teamId)}`,
    projectId: args.projectId,
    schema: deletedResourceSchema,
  });
}
