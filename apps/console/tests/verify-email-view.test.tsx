import userEvent from '@testing-library/user-event';
import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import verifyEmailMessages from '../messages/it/verify-email.json';
import VerifyEmailPage from '@/app/verify-email/page';
import { VerifyEmailView } from '@/components/auth/verify-email-view';
import { ApiError } from '@/lib/api/errors';
import { verifyEmailFromSignedUrl } from '@/lib/auth/service';
import { renderWithProviders } from './helpers';
import {
  unsignedVerificationUrl,
  verificationEmailHash as fileHash,
  verificationSignatureFor,
  verificationUserId as userId,
} from './email-verification-fixtures';

const { replaceMock } = vi.hoisted(() => ({ replaceMock: vi.fn() }));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: replaceMock,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => '/verify-email',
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
  verifyEmailFromSignedUrl: vi.fn(),
}));

const mockedVerify = vi.mocked(verifyEmailFromSignedUrl);

const unsignedUrl = unsignedVerificationUrl(window.location.origin);
const signature = verificationSignatureFor(unsignedUrl);
const signedUrl = `${unsignedUrl}&signature=${signature}`;

function fragmentFor(candidate: string): string {
  return `#verification_url=${encodeURIComponent(candidate)}`;
}

function setVerificationUrl(fragment: string) {
  window.history.replaceState(null, '', `/console/verify-email/${fragment}`);
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

async function flushPromises() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  window.history.replaceState(null, '', '/console/verify-email/');
});

afterEach(() => {
  vi.useRealTimers();
});

describe('VerifyEmailView', () => {
  it('scrubs the fragment into a private ref and requests the exact signed bytes', async () => {
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);

    expect(window.location.hash).toBe('');
    expect(window.location.pathname).toBe('/console/verify-email/');
    expect(await screen.findByText(verifyEmailMessages.success.title)).toBeInTheDocument();
    expect(mockedVerify).toHaveBeenCalledTimes(1);
    expect(mockedVerify).toHaveBeenCalledWith(signedUrl);
  });

  it('renders the success state with the login link and an announced countdown', async () => {
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);

    expect(
      await screen.findByRole('heading', { level: 1, name: verifyEmailMessages.success.title }),
    ).toBeInTheDocument();
    expect(screen.getByText(verifyEmailMessages.success.body)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: verifyEmailMessages.login })).toHaveAttribute(
      'href',
      '/login',
    );
    expect(screen.getByRole('status')).toHaveTextContent(
      'Verrai reindirizzato automaticamente alla pagina di accesso tra 10 secondi.',
    );
  });

  it('keeps the signed url out of the dom, caches, storage and logs', async () => {
    const consoleSpies = [
      vi.spyOn(console, 'log'),
      vi.spyOn(console, 'info'),
      vi.spyOn(console, 'warn'),
      vi.spyOn(console, 'error'),
    ];
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    const { container, queryClient } = renderWithProviders(<VerifyEmailView />);
    await screen.findByText(verifyEmailMessages.success.title);

    expect(container.textContent).not.toContain(signature);
    expect(container.textContent).not.toContain(signedUrl);
    expect(window.location.href).not.toContain(signature);
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
    for (const spy of consoleSpies) {
      for (const call of spy.mock.calls) {
        expect(JSON.stringify(call)).not.toContain(signature);
      }
    }
    for (const spy of consoleSpies) {
      spy.mockRestore();
    }
  });

  it('never seeds an authenticated session from the verification response', async () => {
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    const { queryClient } = renderWithProviders(<VerifyEmailView />);
    await screen.findByText(verifyEmailMessages.success.title);

    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
  });

  it('makes no request and explains a missing or malformed link', async () => {
    const { container, rerender } = renderWithProviders(<VerifyEmailView />);

    expect(
      await screen.findByRole('heading', { level: 1, name: verifyEmailMessages.invalid.title }),
    ).toBeInTheDocument();
    expect(screen.getByText(verifyEmailMessages.invalid.body)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: verifyEmailMessages.login })).toHaveAttribute(
      'href',
      '/login',
    );
    expect(mockedVerify).not.toHaveBeenCalled();
    expect(container.textContent).not.toContain(signature);

    rerender(<VerifyEmailView />);
    expect(mockedVerify).not.toHaveBeenCalled();
  });

  it('rejects strict validation failures without any request or secret leak', async () => {
    const invalidFragments = [
      fragmentFor('https://evil.example/api/v1/auth/email/verify/' + userId + '/' + fileHash),
      fragmentFor(`${window.location.origin}/api/v1/auth/login/${userId}/${fileHash}`),
      fragmentFor(
        `${window.location.origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000`,
      ),
      fragmentFor(
        `${window.location.origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}&extra=1`,
      ),
      fragmentFor(
        `${window.location.origin}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}&signature=${signature}`,
      ),
      fragmentFor(
        `http://user:pass@${window.location.host}/api/v1/auth/email/verify/${userId}/${fileHash}?expires=1893456000&signature=${signature}`,
      ),
    ];

    for (const fragment of invalidFragments) {
      setVerificationUrl(fragment);
      const { container, unmount } = renderWithProviders(<VerifyEmailView />);

      expect(
        await screen.findByRole('heading', { level: 1, name: verifyEmailMessages.invalid.title }),
      ).toBeInTheDocument();
      expect(mockedVerify).not.toHaveBeenCalled();
      expect(container.textContent).not.toContain(signature);
      expect(window.location.hash).toBe('');
      unmount();
    }
  });

  it('shows the expired state for a rejected link without a retry action or timer', async () => {
    vi.useFakeTimers();
    mockedVerify.mockRejectedValue(new ApiError('forbidden', 403));
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);
    await flushPromises();

    expect(screen.getByText(verifyEmailMessages.expired.title)).toBeInTheDocument();
    expect(screen.getByText(verifyEmailMessages.expired.body)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: verifyEmailMessages.login })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: verifyEmailMessages.errors.retry })).toBeNull();
    act(() => {
      vi.advanceTimersByTime(20_000);
    });
    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('offers a retry on network failures and retries with the private ref', async () => {
    const user = userEvent.setup();
    mockedVerify.mockRejectedValueOnce(new ApiError('network'));
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);

    const retry = await screen.findByRole('button', { name: verifyEmailMessages.errors.retry });
    expect(screen.getByText(verifyEmailMessages.errors.network)).toBeInTheDocument();

    mockedVerify.mockResolvedValue(undefined);
    await user.click(retry);

    expect(await screen.findByText(verifyEmailMessages.success.title)).toBeInTheDocument();
    expect(mockedVerify).toHaveBeenCalledTimes(2);
    expect(mockedVerify).toHaveBeenNthCalledWith(1, signedUrl);
    expect(mockedVerify).toHaveBeenNthCalledWith(2, signedUrl);
  });

  it('offers a retry on server failures and maps unknown failures to the server state', async () => {
    mockedVerify.mockRejectedValueOnce(new ApiError('server', 500));
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);

    expect(await screen.findByText(verifyEmailMessages.errors.title)).toBeInTheDocument();
    expect(screen.getByText(verifyEmailMessages.errors.server)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: verifyEmailMessages.errors.retry })).toBeEnabled();
  });

  it('starts no redirect timer while an error state is shown', async () => {
    vi.useFakeTimers();
    mockedVerify.mockRejectedValue(new ApiError('server', 500));
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);
    await flushPromises();
    act(() => {
      vi.advanceTimersByTime(30_000);
    });

    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('navigates to the login page exactly ten seconds after success', async () => {
    vi.useFakeTimers();
    const pending = deferred<void>();
    mockedVerify.mockReturnValue(pending.promise);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);
    await act(async () => {
      pending.resolve();
      await pending.promise;
    });

    expect(screen.getByText(verifyEmailMessages.success.title)).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(9_999);
    });
    expect(replaceMock).not.toHaveBeenCalled();
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(replaceMock).toHaveBeenCalledWith('/login');
  });

  it('announces the remaining seconds while the countdown runs', async () => {
    vi.useFakeTimers();
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);
    await flushPromises();

    expect(screen.getByRole('status')).toHaveTextContent('tra 10 secondi.');
    act(() => {
      vi.advanceTimersByTime(1_000);
    });
    expect(screen.getByRole('status')).toHaveTextContent('tra 9 secondi.');
    act(() => {
      vi.advanceTimersByTime(8_000);
    });
    expect(screen.getByRole('status')).toHaveTextContent('tra 1 secondo.');
  });

  it('cleans the countdown and redirect timer on unmount', async () => {
    vi.useFakeTimers();
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    const { unmount } = renderWithProviders(<VerifyEmailView />);
    await flushPromises();
    unmount();
    act(() => {
      vi.advanceTimersByTime(30_000);
    });

    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('cleans the countdown and redirect timer on manual login navigation', async () => {
    vi.useFakeTimers();
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(<VerifyEmailView />);
    await flushPromises();
    fireEvent.click(screen.getByRole('link', { name: verifyEmailMessages.login }));
    act(() => {
      vi.advanceTimersByTime(30_000);
    });

    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('ignores late responses that resolve after unmount', async () => {
    vi.useFakeTimers();
    const pending = deferred<void>();
    mockedVerify.mockReturnValue(pending.promise);
    setVerificationUrl(fragmentFor(signedUrl));

    const { unmount } = renderWithProviders(<VerifyEmailView />);
    unmount();
    await act(async () => {
      pending.resolve();
      await pending.promise;
    });
    act(() => {
      vi.advanceTimersByTime(30_000);
    });

    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('verifies once and stays consistent under strict mode double mounting', async () => {
    mockedVerify.mockResolvedValue(undefined);
    setVerificationUrl(fragmentFor(signedUrl));

    renderWithProviders(
      <StrictMode>
        <VerifyEmailView />
      </StrictMode>,
    );

    expect(await screen.findByText(verifyEmailMessages.success.title)).toBeInTheDocument();
    expect(mockedVerify).toHaveBeenCalledTimes(1);
    expect(window.location.hash).toBe('');
  });

  it('renders the verification route wrapper with the invalid link state', async () => {
    renderWithProviders(<VerifyEmailPage />);

    await waitFor(() =>
      expect(screen.getByText(verifyEmailMessages.invalid.title)).toBeInTheDocument(),
    );
    expect(mockedVerify).not.toHaveBeenCalled();
  });
});
