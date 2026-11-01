export type ManagementNavItemId =
  | 'panoramica'
  | 'attivita'
  | 'eventi'
  | 'team'
  | 'agenti'
  | 'skills'
  | 'workspace'
  | 'apikeys'
  | 'projectSettings'
  | 'companySettings'
  | 'account';

export type ManagementNavItem = {
  id: ManagementNavItemId;
  href: string;
};

export type ManagementNavGroup = {
  id: 'project' | 'company' | 'account';
  label: 'projectLabel' | 'companyLabel' | 'accountLabel';
  scope: 'project' | 'company' | 'current';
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
      { id: 'eventi', href: '/events' },
      { id: 'team', href: '/team' },
      { id: 'agenti', href: '/agents' },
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
    items: [{ id: 'companySettings', href: '/settings/company/billing' }],
  },
  {
    id: 'account',
    label: 'accountLabel',
    scope: 'current',
    items: [{ id: 'account', href: '/account' }],
  },
];
