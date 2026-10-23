import userEvent from '@testing-library/user-event';
import { screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import RootRedirectPage from '@/app/page';
import { ApiError } from '@/lib/api/errors';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, testUser } from './helpers';

const { replaceMock } = vi.hoisted(() => ({ replaceMock: vi.fn() }));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: replaceMock,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => '/account',
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);

beforeEach(() => {
  vi.clearAllMocks();
});

describe('RootRedirectPage', () => {
  it('redirects authenticated visitors to the dashboard', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderWithProviders(<RootRedirectPage />);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
    expect(screen.getByText(commonMessages.status.redirecting)).toBeInTheDocument();
  });

  it('redirects anonymous visitors to the login page', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    renderWithProviders(<RootRedirectPage />);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
  });

  it('shows a retry path when the session check fails', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockRejectedValueOnce(new ApiError('network')).mockResolvedValue(testUser);
    renderWithProviders(<RootRedirectPage />);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.network);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
  });

  it('shows the server error message for 5xx failures', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('server', 503));
    renderWithProviders(<RootRedirectPage />);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.server);
    expect(replaceMock).not.toHaveBeenCalled();
  });
});
