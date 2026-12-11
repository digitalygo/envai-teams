import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';

describe('Field', () => {
  it('wires the label hint and error to the control', () => {
    render(
      <Field id="nome" label="Nome" hint="Facoltativo" error="Obbligatorio">
        {(control) => <Input {...control} />}
      </Field>,
    );

    const input = screen.getByRole('textbox', { name: 'Nome' });
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAttribute('aria-describedby', 'nome-hint nome-error');
    expect(screen.getByText('Facoltativo')).toHaveAttribute('id', 'nome-hint');
    expect(screen.getByText('Obbligatorio')).toHaveAttribute('id', 'nome-error');
  });

  it('keeps the label accessible when it is visually hidden', () => {
    render(
      <Field id="ricerca" label="Cerca" labelHidden>
        {(control) => <Input {...control} />}
      </Field>,
    );

    const input = screen.getByRole('textbox', { name: 'Cerca' });
    expect(input).not.toHaveAttribute('aria-invalid');
    expect(input).not.toHaveAttribute('aria-describedby');
    expect(screen.getByLabelText('Cerca')).toBe(input);
  });
});

describe('Select and Textarea', () => {
  it('forward refs and native attributes on the select', () => {
    const ref = createRef<HTMLSelectElement>();
    render(
      <Select ref={ref} aria-label="Azienda" defaultValue="a">
        <option value="a">Alpha</option>
      </Select>,
    );

    expect(ref.current).toBeInstanceOf(HTMLSelectElement);
    expect(screen.getByRole('combobox', { name: 'Azienda' })).toHaveValue('a');
  });

  it('forward refs and native attributes on the textarea', () => {
    const ref = createRef<HTMLTextAreaElement>();
    render(<Textarea ref={ref} aria-label="Istruzioni" defaultValue="testo" rows={4} />);

    expect(ref.current).toBeInstanceOf(HTMLTextAreaElement);
    expect(screen.getByRole('textbox', { name: 'Istruzioni' })).toHaveValue('testo');
  });
});

describe('ConfirmDialog', () => {
  it('confirms destructive actions with the explicit confirm label', async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    render(
      <ConfirmDialog
        open
        title="Eliminare il progetto?"
        description="L'operazione non può essere annullata."
        confirmLabel="Elimina progetto"
        cancelLabel="Annulla"
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );

    expect(screen.getByRole('heading', { name: 'Eliminare il progetto?' })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Elimina progetto' }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onCancel).not.toHaveBeenCalled();
  });

  it('cancels from the secondary action', async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    render(
      <ConfirmDialog
        open
        title="Eliminare il progetto?"
        confirmLabel="Elimina progetto"
        cancelLabel="Annulla"
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );

    await user.click(screen.getByRole('button', { name: 'Annulla' }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it('cancels when the native dialog cancel event fires', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    const { container } = render(
      <ConfirmDialog
        open
        title="Eliminare il progetto?"
        confirmLabel="Elimina progetto"
        cancelLabel="Annulla"
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );

    const dialog = container.querySelector('dialog');
    expect(dialog).not.toBeNull();
    fireEvent(dialog as HTMLElement, new Event('cancel', { cancelable: true }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it('renders no dialog content while closed', () => {
    render(
      <ConfirmDialog
        open={false}
        title="Eliminare il progetto?"
        confirmLabel="Elimina progetto"
        cancelLabel="Annulla"
        onConfirm={() => undefined}
        onCancel={() => undefined}
      />,
    );

    expect(
      screen.queryByRole('heading', { name: 'Eliminare il progetto?' }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Elimina progetto' })).not.toBeInTheDocument();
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
        <ConfirmDialog
          open
          title="Eliminare il progetto?"
          confirmLabel="Elimina progetto"
          cancelLabel="Annulla"
          onConfirm={() => undefined}
          onCancel={() => undefined}
        />,
      );

      expect(showModal).toHaveBeenCalledTimes(1);

      rerender(
        <ConfirmDialog
          open={false}
          title="Eliminare il progetto?"
          confirmLabel="Elimina progetto"
          cancelLabel="Annulla"
          onConfirm={() => undefined}
          onCancel={() => undefined}
        />,
      );

      expect(close).toHaveBeenCalledTimes(1);
    } finally {
      HTMLDialogElement.prototype.showModal = originalShowModal;
      HTMLDialogElement.prototype.close = originalClose;
    }
  });
});
