import type { ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import BillingPage from '@/app/billing/page';
import CompanyBillingSettingsPage from '@/app/settings/company/billing/page';
import ProjectSettingsPage from '@/app/settings/project/page';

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

vi.mock('@/components/settings/billing-bookmark-redirect', () => ({
  BillingBookmarkRedirect: () => <div data-testid="billing-bookmark-redirect" />,
}));

vi.mock('@/components/billing/billing-view', () => ({
  BillingView: () => <div data-testid="billing-view" />,
}));

vi.mock('@/components/settings/project-settings-view', () => ({
  ProjectSettingsView: () => <div data-testid="project-settings-view" />,
}));

describe('settings routes', () => {
  it('keeps the old billing route as a company-scoped bookmark redirect', () => {
    render(<BillingPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'false');
    expect(shell).toContainElement(screen.getByTestId('billing-bookmark-redirect'));
    expect(screen.queryByTestId('billing-view')).toBeNull();
  });

  it('renders company billing in a shell that does not require a project', () => {
    render(<CompanyBillingSettingsPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'false');
    expect(shell).toContainElement(screen.getByTestId('billing-view'));
  });

  it('renders project settings in the project-scoped shell', () => {
    render(<ProjectSettingsPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'true');
    expect(shell).toContainElement(screen.getByTestId('project-settings-view'));
  });
});
