import type { ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import WorkspacePage from '@/app/workspace/page';

vi.mock('@/components/shell/management-shell', () => ({
  ManagementShell: ({ children }: { children: ReactNode }) => (
    <div data-testid="management-shell">{children}</div>
  ),
}));

vi.mock('@/components/workspaces/workspace-manager', () => ({
  WorkspaceManager: () => <div data-testid="workspace-manager" />,
}));

describe('workspace route', () => {
  it('renders the management shell with the workspace manager', () => {
    render(<WorkspacePage />);

    expect(screen.getByTestId('management-shell')).toContainElement(
      screen.getByTestId('workspace-manager'),
    );
  });
});
