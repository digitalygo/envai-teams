'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';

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
    <div className="flex flex-col gap-4">
      <Field id="shell-company-select" label={t('selectors.company')}>
        {(control) => (
          <Select
            {...control}
            value={companyId ?? ''}
            disabled={companies.length === 0}
            onChange={(event) => {
              selectCompany(event.target.value);
            }}
          >
            <option value="">{t('selectors.companyPlaceholder')}</option>
            {companies.map((company) => (
              <option key={company.id} value={company.id}>
                {company.name}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field id="shell-project-select" label={t('selectors.project')}>
        {(control) => (
          <Select
            {...control}
            value={projectId ?? ''}
            disabled={projects.length === 0}
            onChange={(event) => {
              selectProject(event.target.value);
            }}
          >
            <option value="">{t('selectors.projectPlaceholder')}</option>
            {projects.map((project) => (
              <option key={project.id} value={project.id}>
                {project.name}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {canCreateProject && createProjectHref !== null && (
        <Link
          href={createProjectHref}
          onClick={guardNavigationClick}
          className="w-fit rounded text-sm font-medium text-accent transition-colors duration-150 hover:text-accent-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
        >
          {t('createProject.action')}
        </Link>
      )}
    </div>
  );
}
