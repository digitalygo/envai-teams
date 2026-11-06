import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { StrictMode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import loginMessages from '../messages/it/login.json';
import registrationMessages from '../messages/it/registration.json';
import { InvitationAcceptView } from '@/components/auth/invitation-accept-view';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import type { AuthUser, InvitationResolution } from '@/lib/auth/schemas';
import {
  acceptInvitation,
  fetchMe,
  login,
  logoutSession,
  registerFromInvitation,
  resolveInvitation,
} from '@/lib/auth/service';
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
  resolveInvitation: vi.fn(),
  acceptInvitation: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogin = vi.mocked(login);
const mockedLogoutSession = vi.mocked(logoutSession);
const mockedRegisterFromInvitation = vi.mocked(registerFromInvitation);
const mockedResolveInvitation = vi.mocked(resolveInvitation);
const mockedAcceptInvitation = vi.mocked(acceptInvitation);

const inviteToken = 'invite-token-value';
const invitedEmail = 'ada@example.com';
const unknownAccount: InvitationResolution = { email: invitedEmail, account_exists: false };
const existingAccount: InvitationResolution = { email: invitedEmail, account_exists: true };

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

function inviteEmailField(container: HTMLElement) {
  return within(container).getByLabelText(registrationMessages.fields.email.label);
}

async function fillInviteRegistration(user: ReturnType<typeof userEvent.setup>) {
  const region = await screen.findByRole('region', {
    name: registrationMessages.invite.register.title,
  });
  await user.type(within(region).getByLabelText(registrationMessages.fields.name.label), 'Ada');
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
  await user.type(within(region).getByLabelText(loginMessages.password.label), 'secret-value');
  await user.click(within(region).getByRole('button', { name: loginMessages.submit }));
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  window.sessionStorage.clear();
  setInviteUrl('');
  mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
  mockedResolveInvitation.mockResolvedValue(unknownAccount);
});

describe('InvitationAcceptView', () => {
  it('captures the fragment token in private memory and scrubs it from the address bar', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const { container, queryClient } = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });

    expect(window.location.hash).toBe('');
    expect(window.location.search).toBe('');
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
    expect(JSON.stringify(queryClient.getQueryCache().getAll())).not.toContain(inviteToken);
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(inviteToken);
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(mockedRegisterFromInvitation).not.toHaveBeenCalled();
    expect(mockedResolveInvitation).toHaveBeenCalledTimes(1);
    const [resolvedToken, signal] = mockedResolveInvitation.mock.calls[0] ?? [];
    expect(resolvedToken).toBe(inviteToken);
    expect(signal).toBeInstanceOf(AbortSignal);
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();
  });

  it('makes no network request at all when the fragment is missing or invalid', async () => {
    setInviteUrl('#broken');
    renderWithProviders(<InvitationAcceptView />);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      registrationMessages.invite.missing.body,
    );
    expect(mockedFetchMe).not.toHaveBeenCalled();
    expect(mockedResolveInvitation).not.toHaveBeenCalled();
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(mockedLogin).not.toHaveBeenCalled();
    expect(mockedRegisterFromInvitation).not.toHaveBeenCalled();
  });

  it('shows a single anonymous region chosen from the resolved account state', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const first = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();
    first.unmount();

    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
    renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.login.title });
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
  });

  it('locks the invited email read-only in both anonymous forms', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const first = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });
    const registerEmail = inviteEmailField(registerRegion());
    expect(registerEmail).toHaveAttribute('readonly');
    expect(registerEmail).toHaveValue(invitedEmail);
    expect(
      within(registerRegion()).getByText(commonMessages.email.invitedHint),
    ).toBeInTheDocument();
    first.unmount();

    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
    renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.login.title });
    const loginEmail = inviteEmailField(loginRegion());
    expect(loginEmail).toHaveAttribute('readonly');
    expect(loginEmail).toHaveValue(invitedEmail);
    expect(within(loginRegion()).getByText(commonMessages.email.invitedHint)).toBeInTheDocument();
  });

  it('submits the exact resolved email even if the dom value is tampered with', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const first = renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });
    const registerEmail = inviteEmailField(registerRegion());
    fireEvent.change(registerEmail, { target: { value: 'evil@example.com' } });
    expect(registerEmail).toHaveValue(invitedEmail);
    await fillInviteRegistration(userEvent.setup());
    expect(mockedRegisterFromInvitation).toHaveBeenCalledWith({
      token: inviteToken,
      name: 'Ada',
      email: invitedEmail,
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    first.unmount();

    setInviteUrl(`#token=${inviteToken}`);
    vi.clearAllMocks();
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    mockedResolveInvitation.mockResolvedValue(existingAccount);
    mockedLogin.mockResolvedValue(testUser);
    renderWithProviders(<InvitationAcceptView />);

    await screen.findByRole('region', { name: registrationMessages.invite.login.title });
    const loginEmail = inviteEmailField(loginRegion());
    fireEvent.change(loginEmail, { target: { value: 'evil@example.com' } });
    expect(loginEmail).toHaveValue(invitedEmail);
    await submitInlineLogin(userEvent.setup());
    expect(mockedLogin).toHaveBeenCalledWith({
      email: invitedEmail,
      password: 'secret-value',
    });
  });

  it('never accepts on render and accepts only after explicit confirmation', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
    mockedAcceptInvitation.mockResolvedValue(testUser);
    renderWithProviders(<InvitationAcceptView />);

    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();

    await userEvent.click(accept);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
    expect(mockedAcceptInvitation).toHaveBeenCalledTimes(1);
    expect(mockedAcceptInvitation).toHaveBeenCalledWith(inviteToken);
  });

  it('keeps the token through the inline login and accepts afterwards', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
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
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    await user.click(accept);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
    expect(mockedAcceptInvitation).toHaveBeenCalledWith(inviteToken);
    expect(window.location.hash).toBe('');
  });

  it('keeps the explicit accept for a matching signed-in identity', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
    mockedAcceptInvitation.mockResolvedValue(testUser);
    renderWithProviders(<InvitationAcceptView />);

    const accept = await screen.findByRole('button', {
      name: registrationMessages.invite.authenticated.accept,
    });
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();

    await userEvent.click(accept);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
  });

  it('refuses the accept for a signed-in identity that does not match the invitation', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedResolveInvitation.mockResolvedValue({
      email: 'invited@example.com',
      account_exists: true,
    });
    const { container } = renderWithProviders(<InvitationAcceptView />);

    expect(
      await screen.findByText(registrationMessages.invite.errors.identityMismatch),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: registrationMessages.invite.authenticated.accept }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();
    expect(
      screen.getByRole('link', { name: registrationMessages.invite.account.action }),
    ).toHaveAttribute('href', '/account');
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
    expect(mockedLogoutSession).not.toHaveBeenCalled();
    expect(container.innerHTML).not.toContain(inviteToken);
  });

  it('creates the profile from the invitation without another company and lands on the guest login notice', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedRegisterFromInvitation.mockResolvedValue({ ...testUser, email_verified: false });
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?invitation_registered=1'));
    expect(mockedRegisterFromInvitation).toHaveBeenCalledWith({
      token: inviteToken,
      name: 'Ada',
      email: invitedEmail,
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(mockedLogin).not.toHaveBeenCalled();
    expect(await screen.findByLabelText(registrationMessages.fields.password.label)).toHaveValue(
      '',
    );
    expect(window.location.hash).toBe('');
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
  });

  it('instructs existing accounts to log in after a registration conflict', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedRegisterFromInvitation.mockRejectedValue(new ApiError('conflict', 409));
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

    expect(
      within(loginRegion()).getByText(registrationMessages.invite.errors.accountExists),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(
      screen.getByRole('heading', { name: registrationMessages.invite.login.title }),
    ).toHaveFocus();
    expect(inviteEmailField(loginRegion())).toHaveValue(invitedEmail);
    expect(container.querySelector('a[href="/register"]')).toBeNull();
    expect(replaceMock).not.toHaveBeenCalled();
    expect(container.innerHTML).not.toContain(inviteToken);
  });

  it('reports a wrong email on the field without exposing the token', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedRegisterFromInvitation.mockRejectedValue(
      new ApiError('validation', 422, {
        email: ['The email address does not match the invitation.'],
      }),
    );
    const { container } = renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    await fillInviteRegistration(user);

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
    mockedResolveInvitation.mockResolvedValue(existingAccount);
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

  it('fails closed on resolver network problems and recovers after an explicit retry', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockRejectedValueOnce(new ApiError('network'));
    renderWithProviders(<InvitationAcceptView />);

    expect(await screen.findByText(registrationMessages.invite.errors.network)).toBeInTheDocument();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });
    expect(mockedResolveInvitation).toHaveBeenCalledTimes(2);
  });

  it('shows the invalid invitation error with no forms when the resolver rejects the token', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockRejectedValue(
      new ApiError('validation', 422, { token: ['The invitation is invalid or has expired.'] }),
    );
    const { container } = renderWithProviders(<InvitationAcceptView />);

    expect(
      await screen.findByText(registrationMessages.invite.errors.invalidToken),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeNull();
    expect(screen.queryByRole('button', { name: commonMessages.actions.retry })).toBeNull();
    expect(
      screen.getByRole('link', { name: registrationMessages.invite.missing.login }),
    ).toHaveAttribute('href', '/login');
    expect(container.innerHTML).not.toContain(inviteToken);
    expect(container.innerHTML).not.toContain('The invitation is invalid or has expired.');
  });

  it('maps csrf and rate limit resolver failures to explicit messages', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockRejectedValueOnce(new ApiError('csrf', 419));
    const first = renderWithProviders(<InvitationAcceptView />);

    expect(await screen.findByText(registrationMessages.invite.errors.csrf)).toBeInTheDocument();
    first.unmount();

    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockRejectedValueOnce(new ApiError('rateLimit', 429));
    renderWithProviders(<InvitationAcceptView />);

    expect(
      await screen.findByText(registrationMessages.invite.errors.rateLimit),
    ).toBeInTheDocument();
  });

  it('clears the token on unexpected session changes and shows the missing state', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedResolveInvitation.mockResolvedValue({ email: 'grace@example.com', account_exists: true });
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

  it('ignores a stale resolver reply after an unexpected identity change', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const pending = deferred<InvitationResolution>();
    mockedResolveInvitation.mockReturnValueOnce(pending.promise);
    const { queryClient, container } = renderWithProviders(<InvitationAcceptView />);

    await waitFor(() => expect(mockedResolveInvitation).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(queryClient.getQueryState(sessionQueryKey)?.error).toMatchObject({
        kind: 'unauthenticated',
      }),
    );
    mockedFetchMe.mockResolvedValue(testUser);
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: sessionQueryKey });
    });

    expect(await screen.findByText(registrationMessages.invite.missing.body)).toBeInTheDocument();

    await act(async () => {
      pending.resolve({ email: 'stale@example.com', account_exists: true });
    });
    expect(screen.getByText(registrationMessages.invite.missing.body)).toBeInTheDocument();
    expect(container.innerHTML).not.toContain('stale@example.com');
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
  });

  it('ignores duplicate invitation registrations while one is pending', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const pending = deferred<AuthUser>();
    mockedRegisterFromInvitation.mockReturnValue(pending.promise);
    renderWithProviders(<InvitationAcceptView />);

    const user = userEvent.setup();
    const region = await screen.findByRole('region', {
      name: registrationMessages.invite.register.title,
    });
    await user.type(within(region).getByLabelText(registrationMessages.fields.name.label), 'Ada');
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
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?invitation_registered=1'));
  });

  it('ignores duplicate acceptances while one is pending', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    mockedFetchMe.mockResolvedValue(testUser);
    mockedResolveInvitation.mockResolvedValue(existingAccount);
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
    const { container } = renderWithProviders(
      <StrictMode>
        <InvitationAcceptView />
      </StrictMode>,
    );

    await screen.findByRole('region', { name: registrationMessages.invite.register.title });

    expect(window.location.hash).toBe('');
    expect(container.innerHTML).not.toContain(inviteToken);
  });

  it('shows only the latest resolver reply under strict mode', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const staleAttempt = deferred<InvitationResolution>();
    mockedResolveInvitation
      .mockReturnValueOnce(staleAttempt.promise)
      .mockResolvedValueOnce(existingAccount);
    const { container } = renderWithProviders(
      <StrictMode>
        <InvitationAcceptView />
      </StrictMode>,
    );

    await screen.findByRole('region', { name: registrationMessages.invite.login.title });
    const firstSignal = mockedResolveInvitation.mock.calls[0]?.[1];
    expect(firstSignal?.aborted).toBe(true);

    await act(async () => {
      staleAttempt.resolve({ email: 'stale@example.com', account_exists: false });
    });
    expect(
      screen.getByRole('region', { name: registrationMessages.invite.login.title }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('region', { name: registrationMessages.invite.register.title }),
    ).toBeNull();
    expect(container.innerHTML).not.toContain('stale@example.com');
  });

  it('aborts the resolver request on unmount and ignores its late reply', async () => {
    setInviteUrl(`#token=${inviteToken}`);
    const pending = deferred<InvitationResolution>();
    mockedResolveInvitation.mockReturnValueOnce(pending.promise);
    const { unmount, container } = renderWithProviders(<InvitationAcceptView />);

    await waitFor(() => expect(mockedResolveInvitation).toHaveBeenCalledTimes(1));
    const signal = mockedResolveInvitation.mock.calls[0]?.[1];
    unmount();

    expect(signal?.aborted).toBe(true);
    await act(async () => {
      pending.resolve({ email: 'late@example.com', account_exists: false });
    });
    expect(container.innerHTML).not.toContain('late@example.com');
  });

  it('leaves no secret behind in storage or caches after unmount', async () => {
    setInviteUrl(`#token=${inviteToken}`);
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
