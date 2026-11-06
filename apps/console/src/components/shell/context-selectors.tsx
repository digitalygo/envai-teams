'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { Building2, ChevronsUpDown, Plus } from 'lucide-react';
import type { ReactNode } from 'react';
import { Select } from '@/components/ui/select';
import { cn } from '@/lib/cn';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';

type ContextSelectorProps = {
  id: string;
  label: string;
  placeholder: string;
  value: string | null;
  options: ReadonlyArray<{ id: string; name: string }>;
  onChange: (value: string) => void;
  icon?: ReactNode;
};

function ContextSelector({
  id,
  label,
  placeholder,
  value,
  options,
  onChange,
  icon,
}: ContextSelectorProps) {
  const selectedName = options.find((option) => option.id === value)?.name ?? placeholder;
  const disabled = options.length === 0;

  return (
    <label
      htmlFor={id}
      className={cn(
        'relative flex h-11 min-w-0 flex-1 items-center rounded-lg px-2 transition-colors sm:flex-initial',
        'focus-within:ring-2 focus-within:ring-accent focus-within:ring-offset-2 focus-within:ring-offset-surface',
        disabled ? 'opacity-60' : 'hover:bg-surface-muted',
      )}
    >
      <span className="sr-only">{label}</span>
      <span aria-hidden="true" className="flex min-w-0 items-center gap-2">
        {icon}
        <span className="truncate text-base text-ink sm:text-sm">{selectedName}</span>
        <ChevronsUpDown className="size-3.5 shrink-0 text-ink-muted" strokeWidth={1.5} />
      </span>
      <Select
        id={id}
        title={selectedName}
        className="absolute inset-0 h-full w-full cursor-pointer opacity-0 disabled:opacity-0"
        value={value ?? ''}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{placeholder}</option>
        {options.map((option) => (
          <option key={option.id} value={option.id}>
            {option.name}
          </option>
        ))}
      </Select>
    </label>
  );
}

export function ContextSelectors() {
  const t = useTranslations('tenancy');
  const {
    companies,
    projects,
    companyId,
    projectId,
    selectCompany,
    selectProject,
    canCreateProject,
    createProjectHref,
  } = useProjectContext();

  return (
    <div className="flex w-full min-w-0 items-center gap-1 sm:w-auto">
      <ContextSelector
        id="shell-company-select"
        label={t('selectors.company')}
        placeholder={t('selectors.companyPlaceholder')}
        value={companyId}
        options={companies}
        onChange={selectCompany}
        icon={
          <span className="flex size-7 shrink-0 items-center justify-center rounded-full border border-border bg-page">
            <Building2 className="size-3.5 text-ink-muted" strokeWidth={1.5} />
          </span>
        }
      />
      <span aria-hidden="true" className="shrink-0 text-xl font-light text-border">
        /
      </span>
      <ContextSelector
        id="shell-project-select"
        label={t('selectors.project')}
        placeholder={t('selectors.projectPlaceholder')}
        value={projectId}
        options={projects}
        onChange={selectProject}
      />
      {canCreateProject && createProjectHref !== null && (
        <Link
          href={createProjectHref}
          onClick={guardNavigationClick}
          title={t('createProject.action')}
          className="flex size-11 shrink-0 items-center justify-center rounded-lg text-ink-muted transition-colors duration-150 hover:bg-surface-muted hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
        >
          <Plus aria-hidden="true" className="size-4" strokeWidth={1.5} />
          <span className="sr-only">{t('createProject.action')}</span>
        </Link>
      )}
    </div>
  );
}
