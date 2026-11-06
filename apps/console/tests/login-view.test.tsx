import userEvent from '@testing-library/user-event';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import loginMessages from '../messages/it/login.json';
import { LoginForm } from '@/components/login/login-form';
import { LoginView } from '@/components/login/login-view';
import { ApiError } from '@/lib/api/errors';
import type { AuthUser } from '@/lib/auth/schemas';
import { fetchMe, login } from '@/lib/auth/service';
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

const mockedLogin = vi.mocked(login);
const mockedFetchMe = vi.mocked(fetchMe);

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

async function fillAndSubmit(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText(loginMessages.email.label), 'ada@example.com');
  await user.type(screen.getByLabelText(loginMessages.password.label), 'secret-value');
  await user.click(screen.getByRole('button', { name: loginMessages.submit }));
}

beforeEach(() => {
  vi.clearAllMocks();
  mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
});

describe('LoginView', () => {
  it('renders the brand panel and the accessible login form', () => {
    renderWithProviders(<LoginView />);

    expect(screen.getByText(loginMessages.brandPanel.headline)).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { level: 1, name: loginMessages.title }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveAttribute(
      'autocomplete',
      'email',
    );
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveAttribute(
      'autocomplete',
      'current-password',
    );
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveAttribute('type', 'email');
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveAttribute('type', 'password');
    expect(screen.getByRole('button', { name: loginMessages.submit })).toBeInTheDocument();
  });

  it('requires the email address before calling the service', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginView />);

    await user.click(screen.getByRole('button', { name: loginMessages.submit }));

    expect(screen.getByText(loginMessages.errors.emailRequired)).toBeInTheDocument();
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveFocus();
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveAttribute(
      'aria-invalid',
      'true',
    );
    expect(mockedLogin).not.toHaveBeenCalled();
  });

  it('requires a valid email address', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginView />);

    await user.type(screen.getByLabelText(loginMessages.email.label), 'not-an-email');
    await user.click(screen.getByRole('button', { name: loginMessages.submit }));

    expect(screen.getByText(loginMessages.errors.emailInvalid)).toBeInTheDocument();
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveFocus();
    expect(mockedLogin).not.toHaveBeenCalled();
  });

  it('requires the password and focuses the password field', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginView />);

    await user.type(screen.getByLabelText(loginMessages.email.label), 'ada@example.com');
    await user.click(screen.getByRole('button', { name: loginMessages.submit }));

    expect(screen.getByText(loginMessages.errors.passwordRequired)).toBeInTheDocument();
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveFocus();
    expect(mockedLogin).not.toHaveBeenCalled();
  });

  it('reports rejected credentials as an alert', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('unauthenticated', 401));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.credentials);
    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('distinguishes network failures from rejected credentials', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('network'));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.network);
  });

  it('reports rate limiting', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('rateLimit', 429));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.rateLimit);
  });

  it('reports csrf failures', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('csrf', 419));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.csrf);
  });

  it('reports server failures', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('server', 500));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.server);
  });

  it('maps 422 field details to field errors', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('validation', 422, { email: ['Invalid email.'] }));
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(loginMessages.errors.invalidData);
    expect(screen.getByText(loginMessages.errors.fieldInvalid)).toBeInTheDocument();
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveAttribute(
      'aria-invalid',
      'true',
    );
  });

  it('navigates to the dashboard after a successful login', async () => {
    const user = userEvent.setup();
    mockedLogin.mockResolvedValue(testUser);
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
  });

  it('disables the submit button and announces progress while pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<AuthUser>();
    mockedLogin.mockReturnValue(pending.promise);
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);

    const submit = screen.getByRole('button', { name: loginMessages.submit });
    expect(submit).toBeDisabled();
    expect(submit).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('status')).toHaveTextContent(loginMessages.submitting);
    pending.resolve(testUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
  });

  it('ignores rapid duplicate submissions while the login is pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<AuthUser>();
    mockedLogin.mockReturnValue(pending.promise);
    renderWithProviders(<LoginView />);

    await fillAndSubmit(user);
    fireEvent.submit(
      screen.getByRole('button', { name: loginMessages.submit }).closest('form') as HTMLFormElement,
    );

    expect(mockedLogin).toHaveBeenCalledTimes(1);
    pending.resolve(testUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
  });

  it('keeps the password out of the rendered output', async () => {
    const user = userEvent.setup();
    mockedLogin.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { container } = renderWithProviders(<LoginView />);

    await fillAndSubmit(user);
    await screen.findByRole('alert');

    expect(container.textContent).not.toContain('secret-value');
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveValue('secret-value');
  });

  it('reveals and hides the password with an accessible toggle that preserves the value', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginView />);

    const password = screen.getByLabelText(loginMessages.password.label);
    await user.type(password, 'secret-value');
    const toggle = screen.getByRole('button', { name: loginMessages.password.show });
    expect(toggle).toHaveAttribute('aria-pressed', 'false');

    await user.click(toggle);
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveAttribute('type', 'text');
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveValue('secret-value');
    expect(screen.getByRole('button', { name: loginMessages.password.hide })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await user.click(screen.getByRole('button', { name: loginMessages.password.hide }));
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveAttribute('type', 'password');
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveValue('secret-value');
  });

  it('links to the public registration page', () => {
    renderWithProviders(<LoginView />);

    expect(screen.getByRole('link', { name: loginMessages.register.link })).toHaveAttribute(
      'href',
      '/register',
    );
    expect(screen.getByText(loginMessages.register.prompt)).toBeInTheDocument();
  });

  it('shows the check email notice from the registration flag without personal data', async () => {
    window.history.replaceState(null, '', '/login?registered=1');
    const { container } = renderWithProviders(<LoginView />);

    const notice = await screen.findByText(loginMessages.registered.notice);
    expect(notice.closest('[role="status"]')).not.toBeNull();
    expect(container.textContent).not.toContain('ada@example.com');
    expect(container.textContent).not.toContain('secret-value');
  });

  it('shows no registration notice without the exact query flag', () => {
    window.history.replaceState(null, '', '/login?registered=0');
    const { rerender } = renderWithProviders(<LoginView />);
    expect(screen.queryByText(loginMessages.registered.notice)).toBeNull();

    window.history.replaceState(null, '', '/login');
    rerender(<LoginView />);
    expect(screen.queryByText(loginMessages.registered.notice)).toBeNull();
  });
});

describe('LoginView invitation registration notice', () => {
  it('shows the invitation notice without the check email notice', async () => {
    window.history.replaceState(null, '', '/login?invitation_registered=1');
    const { container } = renderWithProviders(<LoginView />);

    const notice = await screen.findByText(loginMessages.invitationRegistered.notice);
    expect(notice.closest('[role="status"]')).not.toBeNull();
    expect(screen.queryByText(loginMessages.registered.notice)).toBeNull();
    expect(container.textContent).not.toContain('ada@example.com');
    expect(container.textContent).not.toContain('secret-value');
  });

  it('never shows the check email notice when both markers are present', async () => {
    window.history.replaceState(null, '', '/login?registered=1&invitation_registered=1');
    renderWithProviders(<LoginView />);

    expect(await screen.findByText(loginMessages.invitationRegistered.notice)).toBeInTheDocument();
    expect(screen.queryByText(loginMessages.registered.notice)).toBeNull();
  });
});

describe('LoginForm invited email', () => {
  it('locks the invited email read-only and submits it exactly', async () => {
    const user = userEvent.setup();
    mockedLogin.mockResolvedValue(testUser);
    renderWithProviders(<LoginForm invitedEmail="ada@example.com" />);

    const email = screen.getByLabelText(loginMessages.email.label);
    expect(email).toHaveAttribute('readonly');
    expect(email).toHaveValue('ada@example.com');
    expect(screen.getByText(commonMessages.email.invitedHint)).toBeInTheDocument();

    fireEvent.change(email, { target: { value: 'evil@example.com' } });
    expect(email).toHaveValue('ada@example.com');

    await user.type(screen.getByLabelText(loginMessages.password.label), 'secret-value');
    await user.click(screen.getByRole('button', { name: loginMessages.submit }));

    await waitFor(() =>
      expect(mockedLogin).toHaveBeenCalledWith({
        email: 'ada@example.com',
        password: 'secret-value',
      }),
    );
  });

  it('keeps the normal email field editable without the invited prop', () => {
    renderWithProviders(<LoginForm />);

    const email = screen.getByLabelText(loginMessages.email.label);
    expect(email).not.toHaveAttribute('readonly');
    expect(screen.queryByText(commonMessages.email.invitedHint)).toBeNull();
  });
});

describe('LoginForm inline usage', () => {
  it('hands success to the safe callback instead of navigating away', async () => {
    const user = userEvent.setup();
    const onLoginStart = vi.fn();
    const onLoginSuccess = vi.fn();
    mockedLogin.mockResolvedValue(testUser);
    renderWithProviders(<LoginForm onLoginStart={onLoginStart} onLoginSuccess={onLoginSuccess} />);

    await user.type(screen.getByLabelText(loginMessages.email.label), 'ada@example.com');
    await user.type(screen.getByLabelText(loginMessages.password.label), 'secret-value');
    await user.click(screen.getByRole('button', { name: loginMessages.submit }));

    await waitFor(() => expect(onLoginSuccess).toHaveBeenCalledTimes(1));
    expect(onLoginStart).toHaveBeenCalledTimes(1);
    expect(replaceMock).not.toHaveBeenCalled();
    expect(mockedLogin).toHaveBeenCalledWith({
      email: 'ada@example.com',
      password: 'secret-value',
    });
  });
});
