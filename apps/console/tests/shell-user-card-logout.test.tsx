import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../messages/it/settings.json';
import shellMessages from '../messages/it/shell.json';
import { ManagementShell } from '@/components/shell/management-shell';
import { ApiError } from '@/lib/api/errors';
import { fetchMe, logoutSession } from '@/lib/auth/service';
import {
  clearDeletionFeedback,
  publishDeletionFeedback,
  readDeletionFeedback,
} from '@/lib/project-settings/deletion-feedback';
import { renderWithProviders, testCompany, testProject, testUser } from './helpers';
import {
  createProjectSettingsMockApi,
  type ProjectSettingsMockOptions,
} from './project-settings/fixtures';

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
const mockedLogoutSession = vi.mocked(logoutSession);

const feedback = settingsMessages.project.feedback;

function renderShell(options: ProjectSettingsMockOptions = {}) {
  createProjectSettingsMockApi(options);
  return renderWithProviders(
    <ManagementShell>
      <p>contenuto protetto</p>
    </ManagementShell>,
  );
}

async function requestLogout(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
  await user.click(screen.getByRole('menuitem', { name: shellMessages.logout.action }));
}

beforeEach(() => {
  vi.clearAllMocks();
  clearDeletionFeedback();
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
  mockedLogoutSession.mockResolvedValue('closed');
});

describe('shell user card logout', () => {
  it('clears the deletion feedback on a successful logout', async () => {
    const user = userEvent.setup();
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });
    renderShell();

    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(screen.getByText(feedback.title)).toBeInTheDocument();

    await requestLogout(user);

    await waitFor(() => expect(readDeletionFeedback()).toBeNull());
    expect(screen.queryByText(feedback.title)).toBeNull();
    expect(navigation.replace).toHaveBeenCalledWith('/login');
    expect(mockedLogoutSession).toHaveBeenCalledTimes(1);
  });

  it('never shows a stale deletion banner to the same user logging in again', async () => {
    const user = userEvent.setup();
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'completed',
    });
    const view = renderShell();
    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(screen.getByText(feedback.title)).toBeInTheDocument();

    await requestLogout(user);
    await waitFor(() => expect(readDeletionFeedback()).toBeNull());

    view.unmount();
    navigation.replace.mockClear();
    mockedFetchMe.mockResolvedValue(testUser);
    renderShell();

    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(screen.queryByText(feedback.title)).toBeNull();
    expect(
      screen.queryByText(feedback.completedBody.replace('{name}', testProject.name)),
    ).toBeNull();
    expect(readDeletionFeedback()).toBeNull();
    expect(navigation.replace).not.toHaveBeenCalledWith('/login');
  });

  it('keeps the feedback and the current session when the logout fails', async () => {
    const user = userEvent.setup();
    publishDeletionFeedback({
      userId: testUser.id,
      companyId: testCompany.id,
      projectId: testProject.id,
      projectName: testProject.name,
      outcome: 'pending',
    });
    renderShell();
    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(screen.getByText(feedback.title)).toBeInTheDocument();

    mockedLogoutSession.mockRejectedValue(new ApiError('server', 503));
    await requestLogout(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(shellMessages.logout.failed);
    expect(readDeletionFeedback()).not.toBeNull();
    expect(screen.getByText(feedback.title)).toBeInTheDocument();
    expect(
      screen.getByText(feedback.pendingBody.replace('{name}', testProject.name)),
    ).toBeInTheDocument();
    expect(navigation.replace).not.toHaveBeenCalledWith('/login');
    expect(mockedLogoutSession).toHaveBeenCalledTimes(1);
  });
});
