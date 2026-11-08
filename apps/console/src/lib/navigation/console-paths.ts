export const consoleBasePath = '/console';

export const publicConsolePaths = [
  '/',
  '/login',
  '/register',
  '/verify-email',
  '/invitations/accept',
] as const;

const nonProjectScopedConsolePaths = [
  '/account',
  '/billing',
  '/projects/new',
  '/settings/company',
  '/settings/company/billing',
] as const;

export function normalizeConsolePath(pathname: string): string {
  const trimmed = pathname.replace(/\/+$/, '');
  const withoutBase =
    trimmed === consoleBasePath
      ? ''
      : trimmed.startsWith(`${consoleBasePath}/`)
        ? trimmed.slice(consoleBasePath.length)
        : trimmed;
  return withoutBase === '' ? '/' : withoutBase;
}

export function isPublicConsolePath(pathname: string): boolean {
  return (publicConsolePaths as readonly string[]).includes(normalizeConsolePath(pathname));
}

export function isProjectScopedPath(pathname: string): boolean {
  return !(nonProjectScopedConsolePaths as readonly string[]).includes(
    normalizeConsolePath(pathname),
  );
}
