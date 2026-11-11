'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import { ResourceErrorState, ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { ApiError, type ApiErrorKind } from '@/lib/api/errors';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import {
  emptyProjectFormState,
  isProjectFormDirty,
  projectCreatePayload,
  projectFormIssues,
  type ProjectFormIssue,
  type ProjectFormState,
} from '@/lib/tenancy/project-creation';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';
import { projectListQueryKey } from '@/lib/tenancy/query-keys';
import type { Project } from '@/lib/tenancy/schemas';
import { createCompanyProject } from '@/lib/tenancy/service';

export type CreatedProjectInput = {
  saved: Project;
  companyId: string;
  userId: string;
};

const permissionLossKinds: ReadonlySet<ApiErrorKind> = new Set([
  'forbidden',
  'unauthenticated',
  'emailNotVerified',
]);

function BackLink({ href, label }: { href: string; label: string }) {
  return (
    <Link
      href={href}
      onClick={guardNavigationClick}
      className="w-fit rounded text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
    >
      {label}
    </Link>
  );
}

function SubmitErrorBanner({ error, onRetry }: { error: ApiError; onRetry: () => void }) {
  const t = useTranslations('common');
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      compact
      variant="error"
      title={copy.title}
      description={copy.description}
      action={{ label: t('actions.retry'), onClick: onRetry }}
    />
  );
}

export function ProjectCreateView() {
  const t = useTranslations('tenancy');
  const context = useProjectContext();
  const router = useRouter();
  const queryClient = useQueryClient();
  const sessionView = sessionViewFor(useSession());
  const userId = sessionView.status === 'authenticated' ? sessionView.user.id : '';
  const liveRef = useRef({ companyId: context.companyId, userId, mounted: true });

  useLayoutEffect(() => {
    liveRef.current = { companyId: context.companyId, userId, mounted: true };
    return () => {
      liveRef.current = { ...liveRef.current, mounted: false };
    };
  }, [context.companyId, userId]);

  const cancelHref = context.hrefFor('/dashboard');

  function handleCreated({ saved, companyId, userId }: CreatedProjectInput) {
    const live = liveRef.current;
    const activationSafe = live.mounted && live.userId === userId && live.companyId === companyId;
    if (!activationSafe || saved.company_id !== companyId) {
      return;
    }
    queryClient.setQueryData<Project[]>(projectListQueryKey(companyId), (current) => [
      ...(current ?? []),
      saved,
    ]);
    void queryClient.invalidateQueries({ queryKey: projectListQueryKey(companyId) });
    router.replace(context.hrefFor('/dashboard', { project: saved.id }));
  }

  if (sessionView.status !== 'authenticated') {
    return null;
  }

  const user = sessionView.user;

  if (!user.email_verified) {
    return (
      <div className="flex flex-col gap-6">
        <BackLink href={cancelHref} label={t('createProject.back')} />
        <ResourceState
          variant="error"
          title={t('createProject.unauthorizedTitle')}
          description={t('createProject.unauthorizedBody')}
        />
      </div>
    );
  }

  if (context.pending) {
    return <ResourceState variant="loading" title={t('states.loadingTitle')} />;
  }

  if (context.status === 'error') {
    return context.error === null ? (
      <ResourceState variant="loading" title={t('states.loadingTitle')} />
    ) : (
      <ResourceErrorState error={context.error} onRetry={context.reload} />
    );
  }

  if (!context.canCreateProject) {
    const gateCopy = (() => {
      if (context.status === 'empty-companies') {
        return { title: t('states.emptyCompaniesTitle'), body: t('states.emptyCompaniesBody') };
      }
      if (context.status === 'company-not-found') {
        return { title: t('states.companyNotFoundTitle'), body: t('states.companyNotFoundBody') };
      }
      return {
        title: t('createProject.unauthorizedTitle'),
        body: t('createProject.unauthorizedBody'),
      };
    })();
    return (
      <div className="flex flex-col gap-6">
        <BackLink href={cancelHref} label={t('createProject.back')} />
        <ResourceState variant="error" title={gateCopy.title} description={gateCopy.body} />
      </div>
    );
  }

  return (
    <ProjectCreateForm
      key={`${user.id}:${context.companyId ?? 'none'}`}
      companyId={context.companyId ?? ''}
      companyName={context.company?.name ?? ''}
      userId={user.id}
      cancelHref={cancelHref}
      onCreated={handleCreated}
    />
  );
}

type ProjectCreateFormProps = {
  companyId: string;
  companyName: string;
  userId: string;
  cancelHref: string;
  onCreated: (input: CreatedProjectInput) => void;
};

function ProjectCreateForm(props: ProjectCreateFormProps) {
  const t = useTranslations('tenancy');
  const context = useProjectContext();
  const router = useRouter();
  const [state, setState] = useState<ProjectFormState>(emptyProjectFormState);
  const [submitted, setSubmitted] = useState(false);
  const issues = projectFormIssues(state);
  const dirty = isProjectFormDirty(state);

  const createMutation = useMutation<Project, ApiError, ProjectFormState>({
    mutationFn: (formState) =>
      createCompanyProject({ companyId: props.companyId, body: projectCreatePayload(formState) }),
    onSuccess: (saved) => {
      props.onCreated({ saved, companyId: props.companyId, userId: props.userId });
    },
    onError: (error) => {
      if (permissionLossKinds.has(error.kind)) {
        context.reload();
      }
    },
  });

  const busy = createMutation.isPending;
  const draftGuard = useDraftGuard({
    dirty,
    message: t('createProject.leaveWarning'),
    pending: busy,
  });

  function issueMessage(issue: ProjectFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('createProject.errors.nameRequired');
      case 'nameTooLong':
        return t('createProject.errors.nameTooLong');
      case 'descriptionTooLong':
        return t('createProject.errors.descriptionTooLong');
    }
  }

  function submit() {
    if (busy) {
      return;
    }
    setSubmitted(true);
    if (issues.length > 0) {
      return;
    }
    createMutation.mutate(state);
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    submit();
  }

  function leaveCreate() {
    if (!draftGuard.confirmLeave()) {
      return;
    }
    router.push(props.cancelHref);
  }

  const serverNameError =
    createMutation.error?.kind === 'validation' ? createMutation.error.fields.name?.[0] : undefined;
  const serverDescriptionError =
    createMutation.error?.kind === 'validation'
      ? createMutation.error.fields.description?.[0]
      : undefined;
  const clientNameIssue = issues.find((issue) => issue !== 'descriptionTooLong');
  const clientDescriptionIssue = issues.find((issue) => issue === 'descriptionTooLong');
  const nameError =
    serverNameError ??
    (submitted && clientNameIssue !== undefined ? issueMessage(clientNameIssue) : undefined);
  const descriptionError =
    serverDescriptionError ??
    (submitted && clientDescriptionIssue !== undefined
      ? issueMessage(clientDescriptionIssue)
      : undefined);

  return (
    <div className="flex w-full max-w-2xl flex-col gap-8">
      <header className="flex flex-col gap-2">
        <BackLink href={props.cancelHref} label={t('createProject.back')} />
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('createProject.title')}
        </h1>
        <p className="text-sm leading-relaxed text-ink-muted">{t('createProject.intro')}</p>
        <div className="flex flex-col gap-1">
          <span id="project-create-company-label" className="text-sm font-medium text-ink">
            {t('createProject.company')}
          </span>
          <p
            aria-labelledby="project-create-company-label"
            className="text-sm leading-relaxed text-ink"
          >
            {props.companyName}
          </p>
        </div>
      </header>

      {createMutation.isError && createMutation.error !== null && (
        <SubmitErrorBanner
          error={createMutation.error}
          onRetry={() => {
            submit();
          }}
        />
      )}

      {submitted && issues.length > 0 && (
        <p role="alert" className="text-sm font-medium text-danger">
          {t('createProject.errors.summary')}
        </p>
      )}

      <form className="flex flex-col gap-8" onSubmit={handleSubmit}>
        <fieldset disabled={busy} className="contents">
          <div className="flex flex-col gap-6">
            <Field
              id="project-create-name"
              label={t('createProject.name')}
              hint={t('createProject.nameHint')}
              error={nameError}
            >
              {(control) => (
                <Input
                  {...control}
                  value={state.name}
                  aria-required="true"
                  autoComplete="off"
                  onChange={(event) => setState({ ...state, name: event.target.value })}
                />
              )}
            </Field>
            <Field
              id="project-create-description"
              label={t('createProject.description')}
              hint={t('createProject.descriptionHint')}
              error={descriptionError}
            >
              {(control) => (
                <Textarea
                  {...control}
                  value={state.description}
                  rows={5}
                  onChange={(event) => setState({ ...state, description: event.target.value })}
                />
              )}
            </Field>
          </div>
        </fieldset>

        <div
          aria-busy={busy}
          className="flex flex-wrap items-center gap-3 border-t border-border pt-6"
        >
          <Button type="submit" disabled={busy}>
            {busy ? t('createProject.pending') : t('createProject.submit')}
          </Button>
          <Button type="button" variant="secondary" onClick={leaveCreate} disabled={busy}>
            {t('createProject.cancel')}
          </Button>
        </div>
      </form>
    </div>
  );
}
