import userEvent from '@testing-library/user-event';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import registrationMessages from '../messages/it/registration.json';
import { RegisterView } from '@/components/register/register-view';
import { ApiError } from '@/lib/api/errors';
import type { AuthUser } from '@/lib/auth/schemas';
import { registerAccount, fetchMe } from '@/lib/auth/service';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { renderWithProviders, testUser } from './helpers';

const { replaceMock } = vi.hoisted(() => ({ replaceMock: vi.fn() }));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: replaceMock,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => '/register',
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

const mockedRegisterAccount = vi.mocked(registerAccount);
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
  await user.type(screen.getByLabelText(registrationMessages.fields.name.label), 'Ada Lovelace');
  await user.type(
    screen.getByLabelText(registrationMessages.fields.email.label),
    'ada@example.com',
  );
  await user.type(
    screen.getByLabelText(registrationMessages.fields.companyName.label),
    'Azienda Alpha',
  );
  await user.type(
    screen.getByLabelText(registrationMessages.fields.password.label),
    'secret-value',
  );
  await user.type(
    screen.getByLabelText(registrationMessages.fields.passwordConfirmation.label),
    'secret-value',
  );
  await user.click(screen.getByRole('button', { name: registrationMessages.submit }));
}

beforeEach(() => {
  vi.clearAllMocks();
  mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
});

describe('RegisterView', () => {
  it('renders the accessible registration form with hidden passwords', () => {
    renderWithProviders(<RegisterView />);

    expect(
      screen.getByRole('heading', { level: 1, name: registrationMessages.title }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(registrationMessages.fields.name.label)).toHaveAttribute(
      'autocomplete',
      'name',
    );
    expect(screen.getByLabelText(registrationMessages.fields.email.label)).toHaveAttribute(
      'autocomplete',
      'email',
    );
    expect(screen.getByLabelText(registrationMessages.fields.companyName.label)).toHaveAttribute(
      'autocomplete',
      'organization',
    );
    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveAttribute(
      'autocomplete',
      'new-password',
    );
    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveAttribute(
      'type',
      'password',
    );
    expect(
      screen.getByLabelText(registrationMessages.fields.passwordConfirmation.label),
    ).toHaveAttribute('type', 'password');
    expect(
      screen.getAllByRole('button', { name: registrationMessages.passwordToggle.show }),
    ).toHaveLength(2);
    expect(
      screen.getByLabelText(registrationMessages.fields.companyName.label),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: registrationMessages.login.link })).toHaveAttribute(
      'href',
      '/login',
    );
  });

  it('requires the name before calling the service', async () => {
    const user = userEvent.setup();
    renderWithProviders(<RegisterView />);

    await user.click(screen.getByRole('button', { name: registrationMessages.submit }));

    expect(screen.getByText(registrationMessages.errors.nameRequired)).toBeInTheDocument();
    expect(screen.getByLabelText(registrationMessages.fields.name.label)).toHaveFocus();
    expect(mockedRegisterAccount).not.toHaveBeenCalled();
  });

  it('requires a valid email address and focuses it', async () => {
    const user = userEvent.setup();
    renderWithProviders(<RegisterView />);

    await user.type(screen.getByLabelText(registrationMessages.fields.name.label), 'x'.repeat(256));
    await user.type(screen.getByLabelText(registrationMessages.fields.email.label), 'not-an-email');
    await user.click(screen.getByRole('button', { name: registrationMessages.submit }));

    expect(screen.getByText(registrationMessages.errors.nameInvalid)).toBeInTheDocument();
    expect(screen.getByText(registrationMessages.errors.emailInvalid)).toBeInTheDocument();
    expect(screen.getByLabelText(registrationMessages.fields.name.label)).toHaveFocus();
    expect(mockedRegisterAccount).not.toHaveBeenCalled();
  });

  it('requires the company name and a strong password with matching confirmation', async () => {
    const user = userEvent.setup();
    renderWithProviders(<RegisterView />);

    await user.type(screen.getByLabelText(registrationMessages.fields.name.label), 'Ada Lovelace');
    await user.type(
      screen.getByLabelText(registrationMessages.fields.email.label),
      'ada@example.com',
    );
    await user.type(screen.getByLabelText(registrationMessages.fields.password.label), 'short');
    await user.type(
      screen.getByLabelText(registrationMessages.fields.passwordConfirmation.label),
      'different',
    );
    await user.click(screen.getByRole('button', { name: registrationMessages.submit }));

    expect(screen.getByText(registrationMessages.errors.companyNameRequired)).toBeInTheDocument();
    expect(screen.getByText(registrationMessages.errors.passwordTooShort)).toBeInTheDocument();
    expect(screen.getByText(registrationMessages.errors.passwordMismatch)).toBeInTheDocument();
    expect(screen.getByLabelText(registrationMessages.fields.companyName.label)).toHaveFocus();
    expect(mockedRegisterAccount).not.toHaveBeenCalled();
  });

  it('registers with the mapped payload and lands on the login page without an active session', async () => {
    const user = userEvent.setup();
    mockedRegisterAccount.mockResolvedValue(testUser);
    const { queryClient } = renderWithProviders(<RegisterView />);

    await fillAndSubmit(user);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?registered=1'));
    expect(mockedRegisterAccount).toHaveBeenCalledWith({
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      company_name: 'Azienda Alpha',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(screen.getByLabelText(registrationMessages.fields.name.label)).toHaveValue('');
    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveValue('');
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });

  it('disables the submit button and announces progress while pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<AuthUser>();
    mockedRegisterAccount.mockReturnValue(pending.promise);
    renderWithProviders(<RegisterView />);

    await fillAndSubmit(user);

    const submit = screen.getByRole('button', { name: registrationMessages.submit });
    expect(submit).toBeDisabled();
    expect(submit).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('status')).toHaveTextContent(registrationMessages.submitting);
    pending.resolve(testUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?registered=1'));
  });

  it('never seeds the session from the signup response', async () => {
    const user = userEvent.setup();
    mockedRegisterAccount.mockResolvedValue(testUser);
    const { queryClient } = renderWithProviders(<RegisterView />);

    await fillAndSubmit(user);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?registered=1'));

    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });

  it('maps a duplicate email to the field error and keeps the alert generic', async () => {
    const user = userEvent.setup();
    mockedRegisterAccount.mockRejectedValue(
      new ApiError('validation', 422, { email: ['The email has already been taken.'] }),
    );
    renderWithProviders(<RegisterView />);

    await fillAndSubmit(user);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      registrationMessages.errors.invalidData,
    );
    expect(screen.getByText(registrationMessages.errors.emailTaken)).toBeInTheDocument();
    expect(screen.getByLabelText(registrationMessages.fields.email.label)).toHaveFocus();
  });

  it('reports throttling, network and csrf failures', async () => {
    const user = userEvent.setup();
    mockedRegisterAccount.mockRejectedValueOnce(new ApiError('rateLimit', 429));
    const throttled = renderWithProviders(<RegisterView />);
    await fillAndSubmit(user);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      registrationMessages.errors.rateLimit,
    );
    throttled.unmount();

    mockedRegisterAccount.mockRejectedValueOnce(new ApiError('network'));
    const disconnected = renderWithProviders(<RegisterView />);
    await fillAndSubmit(user);
    expect(await screen.findByRole('alert')).toHaveTextContent(registrationMessages.errors.network);
    disconnected.unmount();

    mockedRegisterAccount.mockRejectedValueOnce(new ApiError('csrf', 419));
    const csrfRejected = renderWithProviders(<RegisterView />);
    await fillAndSubmit(user);
    expect(await screen.findByRole('alert')).toHaveTextContent(registrationMessages.errors.csrf);
    csrfRejected.unmount();

    mockedRegisterAccount.mockRejectedValueOnce(new ApiError('server', 500));
    const failing = renderWithProviders(<RegisterView />);
    await fillAndSubmit(user);
    expect(await screen.findByRole('alert')).toHaveTextContent(registrationMessages.errors.server);
    failing.unmount();
  });

  it('ignores rapid duplicate submissions while the registration is pending', async () => {
    const user = userEvent.setup();
    const pending = deferred<AuthUser>();
    mockedRegisterAccount.mockReturnValue(pending.promise);
    renderWithProviders(<RegisterView />);

    await fillAndSubmit(user);
    fireEvent.submit(
      screen
        .getByRole('button', { name: registrationMessages.submit })
        .closest('form') as HTMLFormElement,
    );

    expect(mockedRegisterAccount).toHaveBeenCalledTimes(1);
    pending.resolve(testUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login?registered=1'));
  });

  it('keeps the typed password through the visibility toggles and out of the output', async () => {
    const user = userEvent.setup();
    mockedRegisterAccount.mockRejectedValue(new ApiError('server', 500));
    const { container } = renderWithProviders(<RegisterView />);

    await user.type(
      screen.getByLabelText(registrationMessages.fields.password.label),
      'secret-value',
    );
    const toggles = screen.getAllByRole('button', {
      name: registrationMessages.passwordToggle.show,
    });
    await user.click(toggles[0] as HTMLElement);

    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveAttribute(
      'type',
      'text',
    );
    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveValue(
      'secret-value',
    );
    await user.click(
      screen.getByRole('button', { name: registrationMessages.passwordToggle.hide }),
    );
    expect(screen.getByLabelText(registrationMessages.fields.password.label)).toHaveAttribute(
      'type',
      'password',
    );

    await user.type(screen.getByLabelText(registrationMessages.fields.name.label), 'Ada Lovelace');
    await user.type(
      screen.getByLabelText(registrationMessages.fields.email.label),
      'ada@example.com',
    );
    await user.type(
      screen.getByLabelText(registrationMessages.fields.companyName.label),
      'Azienda Alpha',
    );
    await user.type(
      screen.getByLabelText(registrationMessages.fields.passwordConfirmation.label),
      'secret-value',
    );
    await user.click(screen.getByRole('button', { name: registrationMessages.submit }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(container.textContent).not.toContain('secret-value');
  });

  it('redirects already authenticated visitors to the account page', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderWithProviders(<RegisterView />);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/account'));
  });
});
