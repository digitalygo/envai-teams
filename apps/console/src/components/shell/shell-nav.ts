export type ManagementNavItemId =
  'panoramica' | 'team' | 'agenti' | 'workspace' | 'apikeys' | 'account';

export type ManagementNavItem = {
  id: ManagementNavItemId;
  href: string | null;
};

export const managementNav: readonly ManagementNavItem[] = [
  { id: 'panoramica', href: '/dashboard' },
  { id: 'team', href: '/team' },
  { id: 'agenti', href: '/agents' },
  { id: 'workspace', href: '/workspace' },
  { id: 'apikeys', href: '/api-keys' },
  { id: 'account', href: '/account' },
];
