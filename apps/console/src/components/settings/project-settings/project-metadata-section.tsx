'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import { ResourceErrorState, ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import {
  projectFormIssues,
  type ProjectFormIssue,
  type ProjectFormState,
} from '@/lib/tenancy/project-creation';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { companyQueryKey, projectListQueryKey } from '@/lib/tenancy/query-keys';
import {
  getProjectMetadata,
  patchProjectMetadataCache,
  projectMetadataQueryKey,
  updateProjectMetadata,
  type ProjectMetadataUpdate,
  type ProjectResource,
} from '@/lib/project-settings/service';

export type ProjectMetadataSectionProps = {
  companyId: string;
  projectId: string;
  userId: string;
  canManage: boolean;
};

const fallbackError = new ApiError('server');

function formFromSnapshot(project: ProjectResource): ProjectFormState {
  return { name: project.name, description: project.description ?? '' };
}

function isMetadataFormDirty(form: ProjectFormState, snapshot: ProjectFormState): boolean {
  return form.name !== snapshot.name || form.description !== snapshot.description;
}

function metadataUpdateFrom(form: ProjectFormState): ProjectMetadataUpdate {
  return { name: form.name, description: form.description === '' ? null : form.description };
}

type MetadataIdentity = {
  userId: string;
  companyId: string;
  projectId: string;
};

type LiveIdentity = MetadataIdentity & { mounted: boolean };

function isAccessError(error: ApiError): boolean {
  return (
    error.kind === 'unauthenticated' || error.kind === 'forbidden' || error.kind === 'notFound'
  );
}

export function ProjectMetadataSection({
  companyId,
  projectId,
  userId,
  canManage,
}: ProjectMetadataSectionProps) {
  const t = useTranslations('settings.project.metadata');
  const queryClient = useQueryClient();
  const scope = { companyId, projectId };
  const metadataQuery = useQuery<ProjectResource, ApiError>({
    queryKey: projectMetadataQueryKey(scope),
    queryFn: ({ signal }) => getProjectMetadata({ scope, signal }),
  });
  const snapshot = metadataQuery.data ?? null;
  const [formOverride, setFormOverride] = useState<ProjectFormState | null>(null);
  const [submitted, setSubmitted] = useState(false);
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);
  const [failure, setFailure] = useState<ApiError | null>(null);
  const summaryRef = useRef<HTMLDivElement>(null);
  const liveIdentity = useRef<LiveIdentity>({ userId, companyId, projectId, mounted: true });
  const inFlightRef = useRef(false);
  useLayoutEffect(() => {
    liveIdentity.current = { userId, companyId, projectId, mounted: true };
    return () => {
      liveIdentity.current = { userId, companyId, projectId, mounted: false };
    };
  }, [userId, companyId, projectId]);

  const snapshotForm = snapshot === null ? null : formFromSnapshot(snapshot);
  const form = formOverride ?? snapshotForm ?? { name: '', description: '' };
  const dirty =
    formOverride !== null && snapshotForm !== null && isMetadataFormDirty(form, snapshotForm);
  const issues = projectFormIssues(form);
  const failureCopy = useApiErrorCopy(failure ?? fallbackError);

  useDraftGuard({
    dirty,
    pending,
    message: t('leaveWarning'),
  });

  function isLive(target: MetadataIdentity): boolean {
    const current = liveIdentity.current;
    return (
      current.mounted &&
      current.userId === target.userId &&
      current.companyId === target.companyId &&
      current.projectId === target.projectId
    );
  }

  function revalidateAccess(): void {
    void queryClient.invalidateQueries({ queryKey: sessionQueryKey });
    void queryClient.invalidateQueries({ queryKey: companyQueryKey() });
    void queryClient.invalidateQueries({ queryKey: projectListQueryKey(companyId) });
  }

  function issueMessage(issue: ProjectFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('errors.nameRequired');
      case 'nameTooLong':
        return t('errors.nameTooLong');
      case 'descriptionTooLong':
        return t('errors.descriptionTooLong');
    }
  }

  async function submitForm(): Promise<void> {
    if (inFlightRef.current || pending || snapshotForm === null) {
      return;
    }
    setSubmitted(true);
    const detected = projectFormIssues(form);
    if (detected.length > 0) {
      window.setTimeout(() => summaryRef.current?.focus(), 0);
      return;
    }
    if (!isMetadataFormDirty(form, snapshotForm)) {
      return;
    }
    inFlightRef.current = true;
    setFailure(null);
    setSaved(false);
    setPending(true);
    const captured: MetadataIdentity = { userId, companyId, projectId };
    try {
      const savedProject = await updateProjectMetadata({
        scope,
        update: metadataUpdateFrom(form),
      });
      if (!isLive(captured)) {
        return;
      }
      setFormOverride(null);
      setSubmitted(false);
      setSaved(true);
      patchProjectMetadataCache(queryClient, scope, savedProject);
    } catch (error) {
      if (!isLive(captured)) {
        return;
      }
      const apiError = error instanceof ApiError ? error : new ApiError('server');
      setFailure(apiError);
      if (isAccessError(apiError)) {
        revalidateAccess();
      }
    } finally {
      inFlightRef.current = false;
      if (isLive(captured)) {
        setPending(false);
      }
    }
  }

  function failureMessage(): string {
    if (failure === null) {
      return '';
    }
    if (failure.kind === 'forbidden') {
      return t('errors.forbidden');
    }
    return failureCopy.description;
  }

  const serverNameError = failure?.kind === 'validation' ? failure.fields.name?.[0] : undefined;
  const serverDescriptionError =
    failure?.kind === 'validation' ? failure.fields.description?.[0] : undefined;
  const clientNameIssue = submitted
    ? issues.find((issue) => issue !== 'descriptionTooLong')
    : undefined;
  const clientDescriptionIssue = submitted
    ? issues.find((issue) => issue === 'descriptionTooLong')
    : undefined;
  const nameError =
    serverNameError ?? (clientNameIssue !== undefined ? issueMessage(clientNameIssue) : undefined);
  const descriptionError =
    serverDescriptionError ??
    (clientDescriptionIssue !== undefined ? issueMessage(clientDescriptionIssue) : undefined);
  const validationWithoutFields =
    failure?.kind === 'validation' &&
    serverNameError === undefined &&
    serverDescriptionError === undefined;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {metadataQuery.isPending ? (
          <ResourceState variant="loading" title={t('loading')} compact />
        ) : metadataQuery.isError && metadataQuery.error !== null ? (
          <ResourceErrorState
            error={metadataQuery.error}
            onRetry={() => void metadataQuery.refetch()}
          />
        ) : snapshot === null || snapshotForm === null ? null : canManage ? (
          <form
            className="flex flex-col gap-4"
            noValidate
            onSubmit={(event: FormEvent<HTMLFormElement>) => {
              event.preventDefault();
              void submitForm();
            }}
          >
            <Field
              id={`project-metadata-name-${projectId}`}
              label={t('nameLabel')}
              error={nameError}
            >
              {(control) => (
                <Input
                  {...control}
                  name="name"
                  autoComplete="off"
                  value={form.name}
                  onChange={(event) => {
                    setFormOverride({ ...form, name: event.target.value });
                    setSaved(false);
                  }}
                />
              )}
            </Field>
            <Field
              id={`project-metadata-description-${projectId}`}
              label={t('descriptionLabel')}
              hint={t('descriptionHint')}
              error={descriptionError}
            >
              {(control) => (
                <Textarea
                  {...control}
                  name="description"
                  rows={4}
                  value={form.description}
                  onChange={(event) => {
                    setFormOverride({ ...form, description: event.target.value });
                    setSaved(false);
                  }}
                />
              )}
            </Field>
            <div ref={summaryRef} tabIndex={-1} className="flex flex-col gap-2 outline-none">
              {submitted && issues.length > 0 && (
                <p role="alert" className="text-sm leading-relaxed text-danger">
                  {t('errors.summary')}
                </p>
              )}
              {failure !== null && (
                <p role="alert" className="text-sm leading-relaxed text-danger">
                  {validationWithoutFields ? t('errors.serverValidation') : failureMessage()}
                </p>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" disabled={pending || !dirty}>
                {pending ? t('savePending') : t('saveAction')}
              </Button>
              <Button
                type="button"
                variant="secondary"
                disabled={pending || !dirty}
                onClick={() => {
                  setFormOverride(null);
                  setSubmitted(false);
                  setFailure(null);
                }}
              >
                {t('cancelAction')}
              </Button>
              {saved && (
                <p role="status" className="text-sm leading-relaxed text-ink-muted">
                  {t('saved')}
                </p>
              )}
            </div>
          </form>
        ) : (
          <div className="flex flex-col gap-4">
            <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1">
                <dt className="text-sm font-medium text-ink">{t('nameLabel')}</dt>
                <dd className="text-base leading-relaxed text-ink">{snapshot.name}</dd>
              </div>
              <div className="flex flex-col gap-1">
                <dt className="text-sm font-medium text-ink">{t('descriptionLabel')}</dt>
                <dd className="text-base leading-relaxed text-ink">
                  {snapshot.description ?? t('descriptionEmpty')}
                </dd>
              </div>
            </dl>
            <p className="text-sm leading-relaxed text-ink-muted">{t('readOnlyNote')}</p>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
