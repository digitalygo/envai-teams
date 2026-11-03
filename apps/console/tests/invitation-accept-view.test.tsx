import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { StrictMode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import loginMessages from '../messages/it/login.json';
import registrationMessages from '../messages/it/registration.json';
import { InvitationAcceptView } from '@/components/auth/invitation-accept-view';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import { acceptInvitation, fetchMe, login, registerFromInvitation } from '@/lib/auth/service';
import { renderWithProviders, testUser, unverifiedUser } from './helpers';

const { replaceMock } = vi.hoisted(() => ({ replaceMock: vi.fn() }));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: replaceMock,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => '/invitations/accept',
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
  registerAccount: vi.fn(),
  registerFromInvitation: vi.fn(),
  acceptInvitation: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogin = vi.mocked(login);
const mockedRegisterFromInvitation = vi.mocked(registerFromInvitation);
const mockedAcceptInvitation = vi.mocked(acceptInvitation);

const inviteToken = 'invite-token-value';

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

function setInviteUrl(fragment: string) {
  window.history.replaceState(null, '', `/console/invitations/accept/${fragment}`);
}

function registerRegion() {
  return screen.getByRole('region', { name: registrationMessages.invite.register.title });
}

function loginRegion() {
  return screen.getByRole('region', { name: registrationMessages.invite.login.title });
}

async function fillInviteRegistration(
  user: ReturnType<typeof userEvent.setup>,
  email = 'ada@example.com',
) {
  const region = await screen.findByRole('region', {
    name: registrationMessages.invite.register.title,
  });
  await user.type(within(region).getByLabelText(registrationMessages.fields.name.label), 'Ada');
  await user.type(within(region).getByLabelText(registrationMessages.fields.email.label), email);
  await user.type(
    within(region).getByLabelText(registrationMessages.fields.password.label),
    'secret-value',
  );
  await user.type(
    within(region).getByLabelText(registrationMessages.fields.passwordConfirmation.label),
    'secret-value',
  );
  await user.click(
    within(region).getByRole('button', { name: registrationMessages.invite.register.submit }),
  );
}

async function submitInlineLogin(user: ReturnType<typeof userEvent.setup>) {
  const region = await screen.findByRole('region', {
    name: registrationMessages.invite.login.title,
  });
  await user.type(within(region).getByLabelText(loginMessages.email.label), 'ada@example.com');
  await user.type(within(region).getByLabelText(loginMessages.password.label), 'secret-value');
  await user.click(within(region).getByRole('button', { name: loginMessages.submit }));
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
  setInviteUrl('');
});

describe('InvitationAcceptView', () => {
  it('captures the fragment token in private memory and scrubs it from the address bar', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { container, queryClient } = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });

    expect(window.location.hash).toBe('');
    expect(window.location.search).toBe('');
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
    expect(JSON.stringify(queryClient.getQueryCache().getAll())).not.toContain(inviteToken);
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(mockedRegisterFromInvitation).not.toHaveBeenCalled();
  });

  it('makes no network request at all when the fragment is missing or invalid', async () => {
    setInviteUrl('#broken');
    renderWithProviders(<InvitationAcceptView />);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      registrationMessages.invite.missing.body,
    );
    expect(mockedFetchMe).not.toHaveBeenCalled();
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(mockedLogin).not.toHaveBeenCalled();
    expect(mockedRegisterFromInvitation).not.toHaveBeenCalled();
  });

  it('never accepts on render and accepts only after explicit confirmation', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedAcceptInvitation.mockResolvedValue(testUser);
    renderWithProviders(<InvitationAcceptView />);

    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();

    await userEvent.click(accept);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
    expect(mockedAcceptInvitation).toHaveBeenCalledTimes(1);
    expect(mockedAcceptInvitation).toHaveBeenCalledWith(inviteToken);
  });

  it('keeps the token through the inline login and accepts afterwards', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe
      .mockRejectedValueOnce(new ApiError('unauthenticated', 401))
      .mockResolvedValue(testUser);
    mockedLogin.mockResolvedValue(testUser);
    mockedAcceptInvitation.mockResolvedValue(testUser);
    renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await screen.findByRole('region', { name: registrationMessages.invite.login.title });
    await submitInlineLogin(user);

    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    expect(mockedFetchMe).toHaveBeenCalledTimes(2);
    await user.click(accept);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
    expect(mockedAcceptInvitation).toHaveBeenCalledWith(inviteToken);
    expect(window.location.hash).toBe('');
  });

  it('creates the profile from the invitation without another company', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedRegisterFromInvitation.mockResolvedValue({ ...testUser, email_verified: false });
    renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
    expect(mockedRegisterFromInvitation).toHaveBeenCalledWith({
      token: inviteToken,
      name: 'Ada',
      email: 'ada@example.com',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
  });

  it('instructs existing accounts to log in inline after a conflict', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedRegisterFromInvitation.mockRejectedValue(new ApiError('conflict', 409));
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

    expect(
      within(loginRegion()).getByText(registrationMessages.invite.errors.accountExists),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { name: registrationMessages.invite.login.title }),
    ).toHaveFocus();
    expect(container.querySelector('a[href="/register"]')).toBeNull();
    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('reports a wrong email on the field without exposing the token', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedRegisterFromInvitation.mockRejectedValue(
      new ApiError('validation', 422, {
        email: ['The email address does not match the invitation.'],
      }),
    );
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user, 'wrong@example.com');

    expect(
      within(registerRegion()).getByText(registrationMessages.invite.errors.emailMismatch),
    ).toBeInTheDocument();
    expect(
      within(registerRegion()).getByLabelText(registrationMessages.fields.email.label),
    ).toHaveFocus();
    expect(container.innerHTML).not.toContain(inviteToken);
  });

  it('shows a generic error for invalid or expired invitations', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedRegisterFromInvitation.mockRejectedValue(
      new ApiError('validation', 422, { token: ['The invitation is invalid or has expired.'] }),
    );
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

    expect(
      await screen.findByText(registrationMessages.invite.errors.invalidToken),
    ).toBeInTheDocument();
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(container.innerHTML).not.toContain('The invitation is invalid or has expired.');

    mockedRegisterFromInvitation.mockRejectedValue(new ApiError('server', 500));
    await user.click(
      within(registerRegion()).getByRole('button', {
        name: registrationMessages.invite.register.submit,
      }),
    );
    expect(await screen.findByText(registrationMessages.invite.errors.server)).toBeInTheDocument();
  });

  it('maps acceptance failures to generic messages and a recovery link', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedAcceptInvitation.mockRejectedValue(
      new ApiError('validation', 422, { token: ['The invitation is invalid or has expired.'] }),
    );
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    await user.click(accept);

    expect(
      await screen.findByText(registrationMessages.invite.errors.invalidToken),
    ).toBeInTheDocument();
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(replaceMock).not.toHaveBeenCalled();

    mockedAcceptInvitation.mockRejectedValue(new ApiError('conflict', 409));
    await user.click(
      screen.getByRole('button', { name: registrationMessages.invite.authenticated.accept }),
    );
    expect(
      await screen.findByText(registrationMessages.invite.errors.alreadyMember),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: registrationMessages.invite.account.action }),
    ).toHaveAttribute('href', '/account');

    mockedAcceptInvitation.mockRejectedValue(new ApiError('network'));
    await user.click(
      screen.getByRole('button', { name: registrationMessages.invite.authenticated.accept }),
    );
    expect(await screen.findByText(registrationMessages.invite.errors.network)).toBeInTheDocument();
  });

  it('clears the token on unexpected session changes and shows the missing state', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    const { queryClient } = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    mockedFetchMe.mockResolvedValue(testUser);
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: sessionQueryKey });
    });

    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(await screen.findByText(registrationMessages.invite.missing.body)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', {
        name: registrationMessages.invite.authenticated.accept,
      }),
    ).not.toBeInTheDocument();
  });

  it('ignores duplicate invitation registrations while one is pending', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const pending = deferred<AuthUser>();
    mockedRegisterFromInvitation.mockReturnValue(pending.promise);
    renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    const region = await screen.findByRole('region', {
      name: registrationMessages.invite.register.title,
    });
    await user.type(within(region).getByLabelText(registrationMessages.fields.name.label), 'Ada');
    await user.type(
      within(region).getByLabelText(registrationMessages.fields.email.label),
      'ada@example.com',
    );
    await user.type(
      within(region).getByLabelText(registrationMessages.fields.password.label),
      'secret-value',
    );
    await user.type(
      within(region).getByLabelText(registrationMessages.fields.passwordConfirmation.label),
      'secret-value',
    );
    await user.click(
      within(region).getByRole('button', { name: registrationMessages.invite.register.submit }),
    );
    fireEvent.submit(
      within(region)
        .getByRole('button', { name: registrationMessages.invite.register.submit })
        .closest('form') as HTMLFormElement,
    );

    expect(mockedRegisterFromInvitation).toHaveBeenCalledTimes(1);
    pending.resolve({ ...testUser, email_verified: false });
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
  });

  it('ignores duplicate acceptances while one is pending', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    const pending = deferred<AuthUser>();
    mockedAcceptInvitation.mockReturnValue(pending.promise);
    renderWithProviders(<InvitationAcceptView />);

    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    await act(async () => {
      accept.click();
      accept.click();
    });

    expect(mockedAcceptInvitation).toHaveBeenCalledTimes(1);
    pending.resolve(testUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
  });

  it('captures the fragment token under strict mode without exposing it', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { container } = renderWithProviders(
      <StrictMode>
        <InvitationAcceptView />
      </StrictMode>,
    );

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });

    expect(window.location.hash).toBe('');
    expect(container.innerHTML).not.toContain(inviteToken);
  });

  it('leaves no secret behind in storage or caches after unmount', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { container, queryClient, unmount } = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });
    expect(container.innerHTML).not.toContain(inviteToken);
    unmount();

    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
    expect(JSON.stringify(queryClient.getQueryCache().getAll())).not.toContain(inviteToken);
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(inviteToken);
  });
});
