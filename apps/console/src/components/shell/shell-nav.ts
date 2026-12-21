import type { Company } from '@/lib/tenancy/schemas';

export type ManagementNavItemId =
  | 'panoramica'
  | 'attivita'
  | 'chiamate'
  | 'eventi'
  | 'immagini'
  | 'team'
  | 'agenti'
  | 'modelli'
  | 'skills'
  | 'workspace'
  | 'apikeys'
  | 'projectSettings'
  | 'fatturazione';

export type ManagementNavItem = {
  id: ManagementNavItemId;
  href: string;
};

export type ManagementNavGroup = {
  id: 'project' | 'company';
  label: 'projectLabel' | 'companyLabel';
  scope: 'project' | 'company';
  items: readonly ManagementNavItem[];
};

export const managementNavGroups: readonly ManagementNavGroup[] = [
  {
    id: 'project',
    label: 'projectLabel',
    scope: 'project',
    items: [
      { id: 'panoramica', href: '/dashboard' },
      { id: 'attivita', href: '/activity' },
      { id: 'chiamate', href: '/calls' },
      { id: 'eventi', href: '/events' },
      { id: 'immagini', href: '/images' },
      { id: 'team', href: '/team' },
      { id: 'agenti', href: '/agents' },
      { id: 'modelli', href: '/models' },
      { id: 'skills', href: '/skills' },
      { id: 'workspace', href: '/workspace' },
      { id: 'apikeys', href: '/api-keys' },
      { id: 'projectSettings', href: '/settings/project' },
    ],
  },
  {
    id: 'company',
    label: 'companyLabel',
    scope: 'company',
    items: [{ id: 'fatturazione', href: '/settings/company/billing' }],
  },
];

export type UserMenuLinkId = 'account' | 'companySettings';

export type UserMenuLinkItem = {
  id: UserMenuLinkId;
  href: string;
  scope: 'current' | 'company';
};

export const userMenuLinkItems: readonly UserMenuLinkItem[] = [
  { id: 'account', href: '/account', scope: 'current' },
  { id: 'companySettings', href: '/settings/company', scope: 'company' },
];

export function canViewCompanySection(args: {
  company: Company | null;
  emailVerified: boolean;
  isSuperAdmin: boolean;
}): boolean {
  if (args.company === null || !args.emailVerified) {
    return false;
  }
  return args.isSuperAdmin || args.company.role === 'admin';
}
