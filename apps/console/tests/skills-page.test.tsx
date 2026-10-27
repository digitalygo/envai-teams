import type { ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import SkillsPage from '@/app/skills/page';

vi.mock('@/components/shell/management-shell', () => ({
  ManagementShell: ({ children }: { children: ReactNode }) => (
    <div data-testid="management-shell">{children}</div>
  ),
}));

vi.mock('@/components/skills/project-skills-view', () => ({
  ProjectSkillsView: () => <div data-testid="project-skills-view" />,
}));

describe('project skills route', () => {
  it('renders the project skill view inside the management shell', () => {
    render(<SkillsPage />);

    expect(screen.getByTestId('management-shell')).toContainElement(
      screen.getByTestId('project-skills-view'),
    );
  });
});
