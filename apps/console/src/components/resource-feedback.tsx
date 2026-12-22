'use client';

import { skipToken, useQuery, type QueryClient, type QueryKey } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';

type Feedback = { kind: 'created'; id: string } | { kind: 'deleted' };
type Resource = 'agents' | 'teams' | 'skills';

function feedbackKey(scope: TenancyScope | null, resource: Resource) {
  return managementQueryKey(scope, 'resource-feedback', resource);
}

export function useResourceFeedback(scope: TenancyScope | null, resource: Resource) {
  return useQuery<Feedback>({ queryKey: feedbackKey(scope, resource), queryFn: skipToken }).data;
}

export function useClearResourceFeedback(
  queryClient: QueryClient,
  scope: TenancyScope | null,
  resource: Resource,
) {
  const companyId = scope?.companyId;
  const projectId = scope?.projectId;
  useEffect(() => {
    if (companyId === undefined || projectId === undefined) return;
    queryClient.removeQueries({
      queryKey: feedbackKey({ companyId, projectId }, resource),
      exact: true,
    });
  }, [companyId, projectId, queryClient, resource]);
}

export function publishResourceCreation<T extends { id: string }>(
  queryClient: QueryClient,
  scope: TenancyScope,
  resource: Resource,
  listKey: QueryKey,
  item: T,
) {
  void queryClient.cancelQueries({ queryKey: listKey, exact: true });
  queryClient.setQueryData<T[]>(listKey, (current) =>
    current === undefined ? current : [item, ...current.filter(({ id }) => id !== item.id)],
  );
  queryClient.setQueryData<Feedback>(feedbackKey(scope, resource), (): Feedback => ({
    kind: 'created',
    id: item.id,
  }));
  void queryClient.invalidateQueries({ queryKey: listKey, exact: true });
}

export function publishResourceDeletion(
  queryClient: QueryClient,
  scope: TenancyScope,
  resource: Resource,
) {
  queryClient.setQueryData<Feedback>(feedbackKey(scope, resource), (): Feedback => ({
    kind: 'deleted',
  }));
}

export function prioritizeCreated<T extends { id: string }>(
  items: readonly T[],
  createdId: string | undefined,
) {
  const created = items.find(({ id }) => id === createdId);
  return created === undefined ? items : [created, ...items.filter(({ id }) => id !== createdId)];
}

export function ResourceFeedback({
  children,
  focus = false,
}: {
  children: string;
  focus?: boolean;
}) {
  const ref = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (!focus) return;
    const frame = requestAnimationFrame(() => ref.current?.focus());
    return () => cancelAnimationFrame(frame);
  }, [children, focus]);
  return (
    <p
      ref={ref}
      role="status"
      tabIndex={focus ? -1 : undefined}
      className="w-fit rounded-lg border border-accent bg-accent-soft px-4 py-2 text-sm font-medium text-ink focus-visible:outline-2 focus-visible:outline-accent"
    >
      {children}
    </p>
  );
}
