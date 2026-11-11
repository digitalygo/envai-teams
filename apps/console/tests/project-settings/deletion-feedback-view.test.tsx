import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import tenancyMessages from '../../messages/it/tenancy.json';
import { ManagementShell } from '@/components/shell/management-shell';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { fetchMe } from '@/lib/auth/service';
import {
  clearDeletionFeedback,
  publishDeletionFeedback,
  readDeletionFeedback,
} from '@/lib/project-settings/deletion-feedback';
import { renderWithProviders, testCompany, testProject, testUser } from '../helpers';
import { createProjectSettingsMockApi, type ProjectSettingsMockOptions } from './fixtures';

const feedback = settingsMessages.project.feedback;

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/dashboard',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
  fetchCsrfToken: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);

function renderShell(options: ProjectSettingsMockOptions = {}) {
  createProjectSettingsMockApi(options);
  return renderWithProviders(
    <ManagementShell>
      <p>contenuto protetto</p>
    </ManagementShell>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  clearDeletionFeedback();
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('project deletion feedback', () => {
  it('keeps the completed cleanup message visible across the no-projects flow', async () => {
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });

    renderShell({ projects: [] });

    expect(await screen.findByText(tenancyMessages.states.noProjectsTitle)).toBeInTheDocument();
    expect(screen.getByText(feedback.title)).toBeInTheDocument();
    expect(
      screen.getByText(feedback.completedBody.replace('{name}', testProject.name)),
    ).toBeInTheDocument();
  });

  it('states pending cleanup without claiming the contents are gone', async () => {
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'pending',
    });

    renderShell();

    expect(
      await screen.findByText(feedback.pendingBody.replace('{name}', testProject.name)),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(feedback.completedBody.replace('{name}', testProject.name)),
    ).toBeNull();
  });

  it('scopes the feedback to its company and clears it on dismiss', async () => {
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: 'cmp_altra',
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });

    renderShell();
    await screen.findByText('contenuto protetto');
    expect(screen.queryByText(feedback.title)).toBeNull();

    act(() => {
      clearDeletionFeedback();
      publishDeletionFeedback({
        userId: testUser.id,
        companyId: testCompany.id,
        projectId: testProject.id,
        projectName: testProject.name,
        outcome: 'completed',
      });
    });

    expect(await screen.findByText(feedback.title)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: feedback.dismiss }));
    await waitFor(() => expect(screen.queryByText(feedback.title)).toBeNull());
    expect(readDeletionFeedback()).toBeNull();
  });

  it('hides and clears feedback published for another user of the same company', async () => {
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });
    mockedFetchMe.mockResolvedValue({
      ...testUser,
      id: 'usr_01j6abcdefghjkmnpqrstvwxyz',
      name: 'Grace Hopper',
      email: 'grace@example.com',
    });

    renderShell();
    await screen.findByText('contenuto protetto');

    expect(screen.queryByText(feedback.title)).toBeNull();
    expect(
      screen.queryByText(feedback.completedBody.replace('{name}', testProject.name)),
    ).toBeNull();
    await waitFor(() => expect(readDeletionFeedback()).toBeNull());
  });

  it('clears the feedback when the session ends', async () => {
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });

    const { queryClient } = renderShell();
    expect(await screen.findByText(feedback.title)).toBeInTheDocument();

    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: sessionQueryKey });
    });

    await waitFor(() => expect(readDeletionFeedback()).toBeNull());
    expect(screen.queryByText(feedback.title)).toBeNull();
  });
});
