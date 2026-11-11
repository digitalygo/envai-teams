import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import apikeysMessages from '../messages/it/apikeys.json';
import teamsMessages from '../messages/it/teams.json';
import { ConfirmDialog, Dialog } from '@/components/ui/dialog';

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const globalsCss = readFileSync(path.join(packageRoot, 'src', 'app', 'globals.css'), 'utf8');
const darkThemeCss = globalsCss.match(/\[data-console-theme='dark'\]\s*\{([^}]+)\}/)?.[1];
if (darkThemeCss === undefined) {
  throw new Error('Missing scoped dark console theme');
}

function tokenDefined(css: string, name: string): boolean {
  return new RegExp(`--color-${name}:\\s*#[0-9a-f]{6};`).test(css);
}

function expectModalSurface(dialog: HTMLElement, css: string) {
  expect(dialog).toHaveClass('bg-surface', 'text-ink', 'border-border', 'shadow-lg');
  expect(dialog.className).toContain('backdrop:bg-backdrop/60');
  for (const name of ['surface', 'ink', 'border', 'backdrop']) {
    expect(tokenDefined(css, name)).toBe(true);
  }
}

type DialogBounds = { left: number; top: number; right: number; bottom: number };

function mockDialogBounds(dialog: HTMLElement, bounds: DialogBounds) {
  vi.spyOn(dialog, 'getBoundingClientRect').mockReturnValue({
    ...bounds,
    x: bounds.left,
    y: bounds.top,
    width: bounds.right - bounds.left,
    height: bounds.bottom - bounds.top,
    toJSON: () => ({}),
  } as DOMRect);
}

function ToggleableDialog({ dismissible = true }: { dismissible?: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <div>
      <button type="button" onClick={() => setOpen(true)}>
        Apri
      </button>
      <Dialog
        open={open}
        title="Titolo del dialog"
        onClose={() => setOpen(false)}
        dismissible={dismissible}
      >
        <button type="button">Azione</button>
        <button type="button" onClick={() => setOpen(false)}>
          Chiudi
        </button>
      </Dialog>
    </div>
  );
}

describe('Dialog', () => {
  it('keeps the dialog centered in the viewport with a bounded size and inner scroll', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <p>contenuto</p>
      </Dialog>,
    );

    const dialog = screen.getByRole('dialog', { name: 'Titolo' });
    expect(dialog.className).toContain('m-auto');
    expect(dialog.className).toContain('w-[min(28rem,');
    expect(dialog.className).toContain('max-h-[calc(100dvh');
    expect(dialog.className).toContain('env(safe-area-inset-left)');
    expect(dialog.className).toContain('env(safe-area-inset-top)');
    expect(dialog).toHaveClass('overflow-y-auto', 'overscroll-contain', 'rounded-lg');
  });

  it('labels the dialog by its title and describes it when a description is given', () => {
    render(
      <Dialog
        open
        title="Titolo del dialog"
        description="Descrizione del dialog"
        onClose={() => undefined}
      >
        <p>contenuto</p>
      </Dialog>,
    );

    const dialog = screen.getByRole('dialog', { name: 'Titolo del dialog' });
    expect(dialog).toHaveAccessibleDescription('Descrizione del dialog');
  });

  it('omits the description wiring when no description is given', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <p>contenuto</p>
      </Dialog>,
    );

    expect(screen.getByRole('dialog', { name: 'Titolo' })).not.toHaveAttribute('aria-describedby');
  });

  it('renders the content only while open', () => {
    const { rerender } = render(
      <Dialog open={false} title="Titolo" onClose={() => undefined}>
        <p>contenuto riservato</p>
      </Dialog>,
    );

    expect(screen.queryByRole('dialog', { name: 'Titolo' })).not.toBeInTheDocument();
    expect(screen.queryByText('contenuto riservato')).not.toBeInTheDocument();

    rerender(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <p>contenuto riservato</p>
      </Dialog>,
    );
    expect(screen.getByRole('dialog', { name: 'Titolo' })).toBeInTheDocument();
    expect(screen.getByText('contenuto riservato')).toBeInTheDocument();
  });

  it('drives the native modal dialog api when the browser provides it', () => {
    const originalShowModal = HTMLDialogElement.prototype.showModal;
    const originalClose = HTMLDialogElement.prototype.close;
    const showModal = vi.fn(function showModal(this: HTMLDialogElement) {
      this.open = true;
    });
    const close = vi.fn(function close(this: HTMLDialogElement) {
      this.open = false;
    });
    HTMLDialogElement.prototype.showModal = showModal;
    HTMLDialogElement.prototype.close = close;

    try {
      const { rerender } = render(
        <Dialog open title="Titolo" onClose={() => undefined}>
          <button type="button">Azione</button>
        </Dialog>,
      );

      expect(showModal).toHaveBeenCalledTimes(1);

      rerender(
        <Dialog open={false} title="Titolo" onClose={() => undefined}>
          <button type="button">Azione</button>
        </Dialog>,
      );

      expect(close).toHaveBeenCalledTimes(1);
    } finally {
      HTMLDialogElement.prototype.showModal = originalShowModal;
      HTMLDialogElement.prototype.close = originalClose;
    }
  });

  it('moves focus to the first focusable element when it opens', async () => {
    const user = userEvent.setup();
    render(<ToggleableDialog />);

    await user.click(screen.getByRole('button', { name: 'Apri' }));
    expect(screen.getByRole('button', { name: 'Azione' })).toHaveFocus();
  });

  it('focuses the dialog itself when the content has no focusable element', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <p>solo testo</p>
      </Dialog>,
    );

    expect(screen.getByRole('dialog', { name: 'Titolo' })).toHaveFocus();
  });

  it.each(['escape', 'backdrop', 'explicit close'])(
    'returns focus to the trigger after %s',
    async (method) => {
      const user = userEvent.setup();
      render(<ToggleableDialog />);
      const trigger = screen.getByRole('button', { name: 'Apri' });

      await user.click(trigger);
      const dialog = screen.getByRole('dialog', { name: 'Titolo del dialog' });
      expect(screen.getByRole('button', { name: 'Azione' })).toHaveFocus();

      if (method === 'escape') {
        fireEvent(dialog, new Event('cancel', { cancelable: true }));
      } else if (method === 'backdrop') {
        mockDialogBounds(dialog, { left: 120, top: 80, right: 568, bottom: 420 });
        fireEvent.click(dialog, { clientX: 24, clientY: 360 });
      } else {
        await user.click(screen.getByRole('button', { name: 'Chiudi' }));
      }

      expect(screen.queryByRole('dialog', { name: 'Titolo del dialog' })).not.toBeInTheDocument();
      expect(trigger).toHaveFocus();
    },
  );

  it('requests dismissal on escape and on backdrop clicks only', () => {
    const onClose = vi.fn();
    render(
      <div>
        <button type="button">Esterno</button>
        <Dialog open title="Titolo" onClose={onClose}>
          <button type="button">Azione</button>
        </Dialog>
      </div>,
    );

    const dialog = screen.getByRole('dialog', { name: 'Titolo' });
    const notCancelled = fireEvent(dialog, new Event('cancel', { cancelable: true }));
    expect(notCancelled).toBe(false);
    expect(onClose).toHaveBeenCalledTimes(1);

    mockDialogBounds(dialog, { left: 120, top: 80, right: 568, bottom: 420 });
    fireEvent.click(dialog, { clientX: 24, clientY: 360 });
    expect(onClose).toHaveBeenCalledTimes(2);

    fireEvent.click(screen.getByRole('button', { name: 'Azione' }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('ignores escape and backdrop while dismissal is disabled', async () => {
    const user = userEvent.setup();
    render(<ToggleableDialog dismissible={false} />);
    await user.click(screen.getByRole('button', { name: 'Apri' }));

    const dialog = screen.getByRole('dialog', { name: 'Titolo del dialog' });
    fireEvent(dialog, new Event('cancel', { cancelable: true }));
    expect(screen.getByRole('dialog', { name: 'Titolo del dialog' })).toBeInTheDocument();

    mockDialogBounds(dialog, { left: 120, top: 80, right: 568, bottom: 420 });
    fireEvent.click(dialog, { clientX: 24, clientY: 360 });
    expect(screen.getByRole('dialog', { name: 'Titolo del dialog' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Azione' })).toHaveFocus();
  });
});

describe('keyboard focus loop', () => {
  it('wraps keyboard focus from the last focusable to the first on tab', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <button type="button">Primo</button>
        <button type="button">Medio</button>
        <button type="button">Ultimo</button>
      </Dialog>,
    );
    const first = screen.getByRole('button', { name: 'Primo' });
    const last = screen.getByRole('button', { name: 'Ultimo' });

    last.focus();
    const notCancelled = fireEvent.keyDown(last, { key: 'Tab' });

    expect(notCancelled).toBe(false);
    expect(first).toHaveFocus();
  });

  it('wraps keyboard focus from the first focusable to the last on shift tab', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <button type="button">Primo</button>
        <button type="button">Medio</button>
        <button type="button">Ultimo</button>
      </Dialog>,
    );
    const first = screen.getByRole('button', { name: 'Primo' });
    const last = screen.getByRole('button', { name: 'Ultimo' });

    first.focus();
    const notCancelled = fireEvent.keyDown(first, { key: 'Tab', shiftKey: true });

    expect(notCancelled).toBe(false);
    expect(last).toHaveFocus();
  });

  it('lets tab and shift tab move on naturally from a middle focusable', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <button type="button">Primo</button>
        <button type="button">Medio</button>
        <button type="button">Ultimo</button>
      </Dialog>,
    );
    const middle = screen.getByRole('button', { name: 'Medio' });

    middle.focus();
    expect(fireEvent.keyDown(middle, { key: 'Tab' })).toBe(true);
    expect(middle).toHaveFocus();
    expect(fireEvent.keyDown(middle, { key: 'Tab', shiftKey: true })).toBe(true);
    expect(middle).toHaveFocus();
  });

  it('keeps keyboard focus on the dialog itself when no focusable is available', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <p>solo testo</p>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Titolo' });

    expect(fireEvent.keyDown(dialog, { key: 'Tab' })).toBe(false);
    expect(dialog).toHaveFocus();
    expect(fireEvent.keyDown(dialog, { key: 'Tab', shiftKey: true })).toBe(false);
    expect(dialog).toHaveFocus();
  });

  it('excludes disabled, hidden and untabbable elements from the loop boundaries', () => {
    render(
      <Dialog open title="Titolo" onClose={() => undefined}>
        <button type="button">Primo</button>
        <button type="button" disabled>
          Disabilitato
        </button>
        <button type="button" hidden>
          Nascosto
        </button>
        <button type="button" style={{ display: 'none' }}>
          Fuori flusso
        </button>
        <button type="button" tabIndex={-1}>
          Fuori ordine
        </button>
        <fieldset disabled>
          <input aria-label="Campo bloccato" />
        </fieldset>
        <input aria-label="Campo riservato" type="hidden" />
        <button type="button">Ultimo</button>
      </Dialog>,
    );
    const first = screen.getByRole('button', { name: 'Primo' });
    const last = screen.getByRole('button', { name: 'Ultimo' });

    last.focus();
    expect(fireEvent.keyDown(last, { key: 'Tab' })).toBe(false);
    expect(first).toHaveFocus();

    first.focus();
    expect(fireEvent.keyDown(first, { key: 'Tab', shiftKey: true })).toBe(false);
    expect(last).toHaveFocus();
  });
});

describe('backdrop hit testing against the dialog bounds', () => {
  const bounds: DialogBounds = { left: 120, top: 80, right: 568, bottom: 420 };

  it('keeps the dialog open for clicks on the inner border and on the scrollbar inside the bounds', () => {
    const onClose = vi.fn();
    render(
      <Dialog open title="Titolo" onClose={onClose}>
        <button type="button">Azione</button>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Titolo' });
    mockDialogBounds(dialog, bounds);

    fireEvent.click(dialog, { clientX: 344, clientY: bounds.top });
    fireEvent.click(dialog, { clientX: bounds.right - 6, clientY: 250 });

    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog', { name: 'Titolo' })).toBeInTheDocument();
  });

  it('closes the dialog for clicks outside the bounds in every direction', () => {
    const onClose = vi.fn();
    render(
      <Dialog open title="Titolo" onClose={onClose}>
        <button type="button">Azione</button>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Titolo' });
    mockDialogBounds(dialog, bounds);

    fireEvent.click(dialog, { clientX: bounds.left - 48, clientY: 250 });
    expect(onClose).toHaveBeenCalledTimes(1);

    fireEvent.click(dialog, { clientX: bounds.right + 24, clientY: 250 });
    expect(onClose).toHaveBeenCalledTimes(2);

    fireEvent.click(dialog, { clientX: 344, clientY: bounds.top - 32 });
    expect(onClose).toHaveBeenCalledTimes(3);

    fireEvent.click(dialog, { clientX: 344, clientY: bounds.bottom + 32 });
    expect(onClose).toHaveBeenCalledTimes(4);
  });

  it('keeps the dialog open for outside clicks while the pending guard disables dismissal', () => {
    const onClose = vi.fn();
    render(
      <Dialog open title="Titolo" onClose={onClose} dismissible={false}>
        <button type="button">Azione</button>
      </Dialog>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Titolo' });
    mockDialogBounds(dialog, bounds);

    fireEvent.click(dialog, { clientX: bounds.left - 48, clientY: 250 });
    fireEvent.click(dialog, { clientX: 344, clientY: bounds.bottom + 32 });

    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog', { name: 'Titolo' })).toBeInTheDocument();
  });
});

describe('ConfirmDialog as shared consumer', () => {
  it('keeps the revoke confirmation contract with focus return', async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    function RevokeHarness() {
      const [open, setOpen] = useState(false);
      return (
        <div>
          <button type="button" onClick={() => setOpen(true)}>
            Revoca la chiave ci-deploy
          </button>
          <ConfirmDialog
            open={open}
            title={apikeysMessages.list.revokeTitle}
            description={apikeysMessages.list.revokeBody.replace('{name}', 'ci-deploy')}
            confirmLabel={apikeysMessages.list.revokeConfirm}
            cancelLabel={apikeysMessages.cancel}
            onConfirm={onConfirm}
            onCancel={() => {
              onCancel();
              setOpen(false);
            }}
          />
        </div>
      );
    }

    render(<RevokeHarness />);
    const trigger = screen.getByRole('button', { name: 'Revoca la chiave ci-deploy' });
    await user.click(trigger);

    const dialog = screen.getByRole('dialog', { name: apikeysMessages.list.revokeTitle });
    expect(dialog).toHaveTextContent(
      apikeysMessages.list.revokeBody.replace('{name}', 'ci-deploy'),
    );
    fireEvent(dialog, new Event('cancel', { cancelable: true }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
    expect(trigger).toHaveFocus();

    await user.click(trigger);
    await user.click(
      within(screen.getByRole('dialog', { name: apikeysMessages.list.revokeTitle })).getByRole(
        'button',
        { name: apikeysMessages.list.revokeConfirm },
      ),
    );
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});

describe.each([
  ['light', globalsCss],
  ['dark', darkThemeCss],
] as const)('%s modal surfaces', (_theme, css) => {
  it('shares the modal surface tokens across the create dialog and confirm consumers', () => {
    render(
      <>
        <Dialog open title={apikeysMessages.create.title} onClose={() => undefined}>
          <p>modulo di creazione</p>
        </Dialog>
        <ConfirmDialog
          open
          title={apikeysMessages.list.revokeTitle}
          confirmLabel={apikeysMessages.list.revokeConfirm}
          cancelLabel={apikeysMessages.cancel}
          onConfirm={() => undefined}
          onCancel={() => undefined}
        />
        <ConfirmDialog
          open
          title={teamsMessages.list.deleteTitle}
          confirmLabel={teamsMessages.list.deleteConfirm}
          cancelLabel={teamsMessages.cancel}
          onConfirm={() => undefined}
          onCancel={() => undefined}
        />
      </>,
    );

    const dialogs = screen.getAllByRole('dialog');
    expect(dialogs).toHaveLength(3);
    for (const dialog of dialogs) {
      expectModalSurface(dialog, css);
    }
  });
});
