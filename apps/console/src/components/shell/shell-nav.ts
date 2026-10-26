export type ManagementNavItemId =
  'panoramica' | 'attivita' | 'eventi' | 'team' | 'agenti' | 'workspace' | 'apikeys' | 'account';

export type ManagementNavItem = {
  id: ManagementNavItemId;
  href: string | null;
};

export const managementNav: readonly ManagementNavItem[] = [
  { id: 'panoramica', href: '/dashboard' },
  { id: 'attivita', href: '/activity' },
  { id: 'eventi', href: '/events' },
  { id: 'team', href: '/team' },
  { id: 'agenti', href: '/agents' },
  { id: 'workspace', href: '/workspace' },
  { id: 'apikeys', href: '/api-keys' },
  { id: 'account', href: '/account' },
];
