import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import { BrandMark } from '@/components/brand-mark';
import { FullStatus } from '@/components/full-status';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/cn';
import { formatDate } from '@/lib/format-date';
import { renderWithProviders } from './helpers';

describe('Button', () => {
  it('defaults to a non-submit button with the primary variant', () => {
    render(<Button>Invia</Button>);

    const button = screen.getByRole('button', { name: 'Invia' });
    expect(button).toHaveAttribute('type', 'button');
    expect(button).toHaveClass('bg-accent-fill', 'hover:bg-accent-fill-strong');
    expect(button).not.toHaveClass('bg-accent', 'hover:bg-accent-strong');
    expect(button).toHaveClass('text-accent-contrast');
  });

  it('uses the semantic foreground for destructive actions', () => {
    render(<Button variant="danger">Elimina</Button>);
    expect(screen.getByRole('button', { name: 'Elimina' })).toHaveClass('text-danger-contrast');
  });

  it('passes through type, disabled state and class overrides', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(
      <Button type="submit" variant="secondary" disabled onClick={onClick}>
        Salva
      </Button>,
    );

    const button = screen.getByRole('button', { name: 'Salva' });
    expect(button).toHaveAttribute('type', 'submit');
    expect(button).toBeDisabled();
    expect(button.className).toContain('border-border');
    await user.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it('invokes the handler when enabled', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<Button onClick={onClick}>Conferma</Button>);

    await user.click(screen.getByRole('button', { name: 'Conferma' }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});

describe('ConfirmDialog colors', () => {
  it('uses an explicit semantic foreground and a dark backdrop', () => {
    render(
      <ConfirmDialog
        open
        title="Conferma"
        confirmLabel="Elimina"
        cancelLabel="Annulla"
        onConfirm={vi.fn()}
        onCancel={vi.fn()}
      />,
    );
    expect(screen.getByRole('dialog')).toHaveClass(
      'text-ink',
      'bg-surface',
      'backdrop:bg-backdrop/60',
    );
  });
});

describe('Input', () => {
  it('forwards the ref and native attributes', () => {
    const ref = createRef<HTMLInputElement>();
    render(<Input ref={ref} aria-invalid="true" name="email" />);

    expect(ref.current).toBeInstanceOf(HTMLInputElement);
    expect(ref.current).toHaveAttribute('name', 'email');
    expect(ref.current).toHaveAttribute('aria-invalid', 'true');
    expect(ref.current?.className).toContain('text-base');
  });
});

describe('Card', () => {
  it('renders the title as a level two heading inside the card', () => {
    render(
      <Card>
        <CardHeader>
          <CardTitle>Identità</CardTitle>
        </CardHeader>
        <CardContent>
          <p>contenuto</p>
        </CardContent>
      </Card>,
    );

    expect(screen.getByRole('heading', { level: 2, name: 'Identità' })).toBeInTheDocument();
    expect(screen.getByText('contenuto')).toBeInTheDocument();
  });
});

describe('Badge', () => {
  it('applies the requested variant', () => {
    render(<Badge variant="success">Verificata</Badge>);

    expect(screen.getByText('Verificata').className).toContain('bg-success-soft');
  });
});

describe('FullStatus', () => {
  it('announces polite status messages', () => {
    render(<FullStatus message={commonMessages.status.loading} />);

    expect(screen.getByRole('status')).toHaveTextContent(commonMessages.status.loading);
  });

  it('announces urgent errors and triggers the retry action', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(
      <FullStatus
        tone="error"
        role="alert"
        message={commonMessages.errors.network}
        action={{ label: commonMessages.actions.retry, onClick }}
      />,
    );

    expect(screen.getByRole('alert')).toHaveTextContent(commonMessages.errors.network);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it('shows a spinner while pending', () => {
    const { container } = render(<FullStatus pending message={commonMessages.status.loading} />);

    expect(container.querySelector('.animate-spin')).toBeInTheDocument();
  });
});

describe('BrandMark', () => {
  it('renders the product identity in both tones', () => {
    const { container, rerender } = renderWithProviders(<BrandMark />);
    expect(screen.getByText(commonMessages.brand.name)).toBeInTheDocument();
    expect(container.querySelector('img')).toHaveAttribute('src', '/console/brand/envai-logo.svg');
    expect(container.querySelector('img')).toHaveAttribute('alt', '');
    expect(screen.getByText(commonMessages.brand.product)).toHaveClass('text-ink-muted');

    rerender(<BrandMark tone="dark" />);
    expect(container.querySelector('img')).toHaveAttribute('src', '/console/brand/envai-logo.svg');
    expect(screen.getByText(commonMessages.brand.product)).toHaveClass('text-page/75');
  });
});

describe('formatDate', () => {
  it('formats iso timestamps in italian', () => {
    expect(formatDate('2026-03-04T10:15:00.000000Z')).toBe('4 marzo 2026');
  });

  it('returns null for invalid timestamps', () => {
    expect(formatDate('not-a-date')).toBeNull();
    expect(formatDate('')).toBeNull();
  });
});

describe('cn', () => {
  it('merges class names and resolves conflicts', () => {
    expect(cn('px-2', 'px-4')).toBe('px-4');
    expect(cn('text-sm', undefined, false && 'hidden')).toBe('text-sm');
  });
});
