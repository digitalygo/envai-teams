'use client';

import { createContext, useContext, type ReactNode } from 'react';
import type { AuthUser } from '@/lib/auth/schemas';

const ManagementUserContext = createContext<AuthUser | null>(null);

export function ManagementUserProvider({
  user,
  children,
}: {
  user: AuthUser;
  children: ReactNode;
}) {
  return <ManagementUserContext.Provider value={user}>{children}</ManagementUserContext.Provider>;
}

export function useManagementUser(): AuthUser {
  const user = useContext(ManagementUserContext);
  if (user === null) {
    throw new Error('useManagementUser must be used inside ManagementShell');
  }
  return user;
}
