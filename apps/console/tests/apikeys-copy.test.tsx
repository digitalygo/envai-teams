import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import apikeysMessages from '../messages/it/apikeys.json';
import { ApiKeyReveal } from '@/components/apikeys/api-key-reveal';
import { renderWithProviders } from './helpers';

const syntheticToken = 'envai_sk_synthetic-copy-test-token-not-real';

type LegacyCopy = ReturnType<typeof vi.fn>;

function useModernClipboard(writeText: LegacyCopy) {
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });
}

function useInsecureContextWithoutClipboard() {
  Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
  Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
}

function useLegacyCopy(execCommand: LegacyCopy) {
  Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true });
}

function selectionSnapshot(input: HTMLInputElement) {
  return { start: input.selectionStart, end: input.selectionEnd, length: input.value.length };
}

function tokenInput(): HTMLInputElement {
  return screen.getByLabelText(apikeysMessages.reveal.tokenLabel) as HTMLInputElement;
}

afterEach(() => {
  Reflect.deleteProperty(window, 'isSecureContext');
  Reflect.deleteProperty(navigator, 'clipboard');
  Reflect.deleteProperty(document, 'execCommand');
});

describe('ApiKeyReveal copy', () => {
  it('copies with the modern clipboard only after the explicit copy click', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockResolvedValue(undefined);
    const execCommand = vi.fn().mockReturnValue(true);
    useModernClipboard(writeText);
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    expect(writeText).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copied)).toBeInTheDocument(),
    );
    expect(writeText).toHaveBeenCalledExactlyOnceWith(syntheticToken);
    expect(execCommand).not.toHaveBeenCalled();
  });

  it('reports copied when the modern write rejects and the legacy command succeeds', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockRejectedValue(new Error('denied'));
    const execCommand = vi.fn().mockImplementation(() => {
      const input = tokenInput();
      expect(selectionSnapshot(input)).toEqual({
        start: 0,
        end: syntheticToken.length,
        length: syntheticToken.length,
      });
      return true;
    });
    useModernClipboard(writeText);
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copied)).toBeInTheDocument(),
    );
    expect(execCommand).toHaveBeenCalledExactlyOnceWith('copy');
  });

  it('copies through the legacy selection when the clipboard api is absent', async () => {
    const user = userEvent.setup();
    const execCommand = vi.fn().mockReturnValue(true);
    useInsecureContextWithoutClipboard();
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copied)).toBeInTheDocument(),
    );
    expect(execCommand).toHaveBeenCalledExactlyOnceWith('copy');
  });

  it('instructs manual selection when the legacy command reports failure', async () => {
    const user = userEvent.setup();
    const execCommand = vi.fn().mockReturnValue(false);
    useInsecureContextWithoutClipboard();
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyUnavailable)).toBeInTheDocument(),
    );
    expect(screen.queryByText(apikeysMessages.reveal.copied)).not.toBeInTheDocument();
    const input = tokenInput();
    expect(input).toHaveFocus();
    expect(selectionSnapshot(input)).toEqual({
      start: 0,
      end: syntheticToken.length,
      length: syntheticToken.length,
    });
  });

  it('instructs manual selection when the legacy command throws', async () => {
    const user = userEvent.setup();
    const execCommand = vi.fn().mockImplementation(() => {
      throw new Error('not implemented');
    });
    useInsecureContextWithoutClipboard();
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyUnavailable)).toBeInTheDocument(),
    );
    expect(screen.queryByText(apikeysMessages.reveal.copied)).not.toBeInTheDocument();
    const input = tokenInput();
    expect(input).toHaveFocus();
    expect(selectionSnapshot(input)).toEqual({
      start: 0,
      end: syntheticToken.length,
      length: syntheticToken.length,
    });
  });

  it('keeps the modern failure outcome when both copy paths fail', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockRejectedValue(new Error('denied'));
    const execCommand = vi.fn().mockReturnValue(false);
    useModernClipboard(writeText);
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyFailed)).toBeInTheDocument(),
    );
    expect(screen.queryByText(apikeysMessages.reveal.copied)).not.toBeInTheDocument();
    expect(execCommand).toHaveBeenCalledExactlyOnceWith('copy');
    expect(tokenInput()).toHaveFocus();
  });

  it('treats a clipboard without writeText as unavailable and selects the token', async () => {
    const user = userEvent.setup();
    const execCommand = vi.fn().mockReturnValue(false);
    Object.defineProperty(navigator, 'clipboard', { value: {}, configurable: true });
    Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true });
    useLegacyCopy(execCommand);
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    await user.click(screen.getByRole('button', { name: apikeysMessages.reveal.copy }));

    await waitFor(() =>
      expect(screen.getByText(apikeysMessages.reveal.copyUnavailable)).toBeInTheDocument(),
    );
    expect(execCommand).toHaveBeenCalledExactlyOnceWith('copy');
    expect(screen.queryByText(apikeysMessages.reveal.copied)).not.toBeInTheDocument();
  });

  it('reveals the token once and moves focus to the reveal content on mount', () => {
    renderWithProviders(<ApiKeyReveal token={syntheticToken} onDismiss={() => undefined} />);

    expect(screen.getAllByDisplayValue(syntheticToken)).toHaveLength(1);
    expect(document.activeElement).toHaveAttribute('tabindex', '-1');
    expect(document.activeElement).toContainElement(tokenInput());
  });
});
