import { Component, type ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ManagementLayout } from '@/components/shell/management-layout';
import { useManagementUser } from '@/components/shell/management-user';
import {
  isProjectScopedPath,
  isPublicConsolePath,
  normalizeConsolePath,
} from '@/lib/navigation/console-paths';

const navigation = vi.hoisted(() => ({
  pathname: '/dashboard',
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn(), prefetch: vi.fn(), back: vi.fn() }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/components/shell/management-shell', () => ({
  ManagementShell: ({
    children,
    projectScoped = true,
  }: {
    children: ReactNode;
    projectScoped?: boolean;
  }) => (
    <div data-testid="management-shell" data-project-scoped={String(projectScoped)}>
      {children}
    </div>
  ),
}));

beforeEach(() => {
  navigation.pathname = '/dashboard';
});

describe('console path normalization', () => {
  it('strips trailing slashes and the console base path', () => {
    expect(normalizeConsolePath('/console')).toBe('/');
    expect(normalizeConsolePath('/console/')).toBe('/');
    expect(normalizeConsolePath('/console/dashboard/')).toBe('/dashboard');
    expect(normalizeConsolePath('/console/dashboard')).toBe('/dashboard');
    expect(normalizeConsolePath('/dashboard/')).toBe('/dashboard');
    expect(normalizeConsolePath('/')).toBe('/');
  });

  it('marks the public entry paths and the non-project management paths', () => {
    expect(isPublicConsolePath('/console/login/')).toBe(true);
    expect(isPublicConsolePath('/invitations/accept/')).toBe(true);
    expect(isPublicConsolePath('/console/dashboard/')).toBe(false);
    expect(isProjectScopedPath('/account')).toBe(false);
    expect(isProjectScopedPath('/console/billing/')).toBe(false);
    expect(isProjectScopedPath('/projects/new')).toBe(false);
    expect(isProjectScopedPath('/console/settings/company/')).toBe(false);
    expect(isProjectScopedPath('/settings/company/billing')).toBe(false);
    expect(isProjectScopedPath('/settings/project')).toBe(true);
    expect(isProjectScopedPath('/settings/company/billing-2')).toBe(true);
    expect(isProjectScopedPath('/dashboard')).toBe(true);
  });
});

describe('ManagementLayout', () => {
  it('renders the route content inside the persistent shell', () => {
    render(
      <ManagementLayout>
        <p>contenuto della pagina</p>
      </ManagementLayout>,
    );

    expect(screen.getByTestId('management-shell')).toContainElement(
      screen.getByText('contenuto della pagina'),
    );
    expect(screen.getByTestId('management-shell')).toHaveAttribute('data-project-scoped', 'true');
  });

  it.each([
    '/account',
    '/console/account/',
    '/settings/company',
    '/console/settings/company/',
    '/settings/company/billing',
    '/console/settings/company/billing/',
    '/billing',
    '/console/billing/',
    '/projects/new',
    '/console/projects/new/',
  ])('derives a non-project scope for %s', (pathname) => {
    navigation.pathname = pathname;
    render(
      <ManagementLayout>
        <p>contenuto protetto</p>
      </ManagementLayout>,
    );

    expect(screen.getByTestId('management-shell')).toHaveAttribute('data-project-scoped', 'false');
  });

  it.each([
    '/dashboard',
    '/console/dashboard/',
    '/activity',
    '/activity/explore',
    '/events',
    '/team',
    '/team/test',
    '/agents',
    '/skills',
    '/workspace',
    '/api-keys',
    '/settings/project',
  ])('derives a project scope for %s', (pathname) => {
    navigation.pathname = pathname;
    render(
      <ManagementLayout>
        <p>contenuto protetto</p>
      </ManagementLayout>,
    );

    expect(screen.getByTestId('management-shell')).toHaveAttribute('data-project-scoped', 'true');
  });
});

describe('useManagementUser', () => {
  it('raises outside the authenticated shell', () => {
    class ErrorBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
      state = { failed: false };

      static getDerivedStateFromError() {
        return { failed: true };
      }

      render() {
        return this.state.failed ? <p>errore catturato</p> : this.props.children;
      }
    }

    function OutsideShell() {
      useManagementUser();
      return null;
    }

    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
    render(
      <ErrorBoundary>
        <OutsideShell />
      </ErrorBoundary>,
    );

    expect(screen.getByText('errore catturato')).toBeInTheDocument();
    consoleError.mockRestore();
  });
});
