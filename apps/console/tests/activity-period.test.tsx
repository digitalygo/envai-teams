import { act, fireEvent, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ActivityPeriod } from '@/components/activity/activity-period';
import type { ActivityWindow } from '@/lib/activity/service';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';
import { renderWithProviders } from './helpers';

const period = { from: '2026-10-01', to: '2026-10-07' };

function trigger() {
  return screen.getByRole('button', { name: /^Periodo:/ });
}

async function openPicker() {
  await userEvent.click(trigger());
  return screen.getByRole('dialog', { name: 'Periodo' });
}

function setDates(from: string, to: string) {
  fireEvent.change(screen.getByLabelText('Dal'), { target: { value: from } });
  fireEvent.change(screen.getByLabelText('Al'), { target: { value: to } });
}

function AppliedPeriod({ onApply }: { onApply: (window: ActivityWindow) => void }) {
  const [window, setWindow] = useState(period);
  return (
    <ActivityPeriod
      window={window}
      onApply={(next) => {
        onApply(next);
        setWindow(next);
      }}
    />
  );
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-10-23T23:30:00.000Z'));
});

afterEach(() => {
  vi.useRealTimers();
});

describe('compact activity period', () => {
  it('shows the applied UTC range without exposing the form until opened', async () => {
    const onApply = vi.fn();
    renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    expect(screen.getAllByRole('button')).toHaveLength(1);
    expect(trigger()).toHaveAccessibleName('Periodo: 1 ott 2026 – 7 ott 2026');
    expect(trigger()).toHaveAttribute('aria-expanded', 'false');
    expect(trigger()).toHaveAttribute('aria-haspopup', 'dialog');
    expect(screen.queryByLabelText('Dal')).toBeNull();
    const panel = await openPicker();
    expect(trigger()).toHaveAttribute('aria-expanded', 'true');
    expect(trigger()).toHaveAttribute('aria-controls', panel.id);
    expect(screen.getByRole('button', { name: 'Ultimi 7 giorni' })).toHaveFocus();
    expect(within(panel).getByLabelText('Dal')).toHaveValue(period.from);
    expect(within(panel).getByLabelText('Al')).toHaveValue(period.to);
    expect(within(panel).getByText(/Giorni inclusi · massimo 365/)).toBeInTheDocument();
    expect(screen.getByRole('form', { name: 'Periodo personalizzato' })).toBeInTheDocument();
    expect(onApply).not.toHaveBeenCalled();
  });

  it.each([7, 30, 90])('applies the %i-day inclusive UTC preset once and closes', async (days) => {
    const onApply = vi.fn();
    renderWithProviders(<AppliedPeriod onApply={onApply} />);
    await openPicker();
    await userEvent.click(screen.getByRole('button', { name: `Ultimi ${days} giorni` }));
    expect(onApply).toHaveBeenCalledExactlyOnceWith({
      from: utcDaysAgo(days - 1),
      to: '2026-10-23',
    });
    expect(trigger()).toHaveAccessibleName(`Periodo: Ultimi ${days} giorni`);
    expect(trigger()).toHaveFocus();
    expect(screen.queryByRole('dialog')).toBeNull();
    await openPicker();
    expect(screen.getByRole('button', { name: `Ultimi ${days} giorni` })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByLabelText('Dal')).toHaveValue(utcDaysAgo(days - 1));
    expect(screen.getByLabelText('Al')).toHaveValue(utcToday());
  });

  it.each([
    { from: '', to: '2026-10-07' },
    { from: '2026-10-01', to: '' },
    { from: '2026-10-08', to: '2026-10-07' },
    { from: '2026-01-01', to: '2027-01-01' },
    { from: '2026-02-30', to: '2026-03-01' },
  ])('keeps an invalid custom range open without applying: $from to $to', async (window) => {
    const onApply = vi.fn();
    renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    await openPicker();
    setDates(window.from, window.to);
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    const error = screen.getByRole('alert');
    expect(error).toHaveTextContent(
      'Scegli date valide, in ordine, per un massimo di 365 giorni UTC.',
    );
    for (const label of ['Dal', 'Al']) {
      expect(screen.getByLabelText(label)).toHaveAttribute('aria-invalid', 'true');
      expect(screen.getByLabelText(label)).toHaveAttribute('aria-describedby', error.id);
    }
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(trigger()).toHaveAccessibleName('Periodo: 1 ott 2026 – 7 ott 2026');
    expect(onApply).not.toHaveBeenCalled();
  });

  it.each([
    { from: '2026-01-01', to: '2026-12-31' },
    { from: '2026-10-07', to: '2026-10-07' },
    { from: '2024-02-29', to: '2024-03-01' },
  ])('applies a valid inclusive custom range once: $from to $to', async (window) => {
    const onApply = vi.fn();
    renderWithProviders(<AppliedPeriod onApply={onApply} />);
    await openPicker();
    setDates(window.from, window.to);
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(onApply).toHaveBeenCalledExactlyOnceWith(window);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(trigger()).toHaveFocus();
    await openPicker();
    expect(screen.getByLabelText('Dal')).toHaveValue(window.from);
    expect(screen.getByLabelText('Al')).toHaveValue(window.to);
  });

  it('allows correcting a rejected custom range and clears errors on the next open', async () => {
    const onApply = vi.fn();
    renderWithProviders(<AppliedPeriod onApply={onApply} />);
    await openPicker();
    setDates('2025-01-01', '2026-10-07');
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(screen.getByRole('alert')).toBeInTheDocument();
    setDates('2026-01-01', '2026-01-03');
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    expect(onApply).toHaveBeenCalledExactlyOnceWith({ from: '2026-01-01', to: '2026-01-03' });
    await openPicker();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByLabelText('Dal')).not.toHaveAttribute('aria-invalid');
  });

  it('allows reapplying an unchanged range once for each explicit submission', async () => {
    const onApply = vi.fn();
    renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    for (let count = 1; count <= 2; count += 1) {
      await openPicker();
      await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
      expect(onApply).toHaveBeenCalledTimes(count);
      expect(onApply).toHaveBeenLastCalledWith(period);
      expect(screen.queryByRole('dialog')).toBeNull();
    }
  });

  it.each(['cancel', 'escape', 'trigger'])(
    'discards drafts and errors after %s',
    async (method) => {
      const onApply = vi.fn();
      renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
      await openPicker();
      setDates('2025-01-01', '2026-10-07');
      await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
      if (method === 'cancel') {
        await userEvent.click(screen.getByRole('button', { name: 'Annulla' }));
      } else if (method === 'escape') {
        await userEvent.click(screen.getByLabelText('Dal'));
        await userEvent.keyboard('{Escape}');
      } else {
        await userEvent.click(trigger());
      }
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(trigger()).toHaveFocus();
      expect(onApply).not.toHaveBeenCalled();
      await openPicker();
      expect(screen.getByLabelText('Dal')).toHaveValue(period.from);
      expect(screen.getByLabelText('Al')).toHaveValue(period.to);
      expect(screen.queryByRole('alert')).toBeNull();
    },
  );

  it('closes on an outside pointer without stealing focus and discards the draft', async () => {
    const onApply = vi.fn();
    renderWithProviders(
      <>
        <ActivityPeriod window={period} onApply={onApply} />
        <button>Fuori</button>
      </>,
    );
    await openPicker();
    setDates('2026-10-02', '2026-10-03');
    await userEvent.click(screen.getByRole('button', { name: 'Fuori' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('button', { name: 'Fuori' })).toHaveFocus();
    expect(onApply).not.toHaveBeenCalled();
    await openPicker();
    expect(screen.getByLabelText('Dal')).toHaveValue(period.from);
  });

  it('closes when keyboard focus leaves but not when it moves inside', async () => {
    const onApply = vi.fn();
    renderWithProviders(
      <>
        <ActivityPeriod window={period} onApply={onApply} />
        <button>Fuori</button>
      </>,
    );
    await openPicker();
    await userEvent.keyboard('{ArrowDown}');
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await userEvent.tab();
    expect(screen.getByRole('button', { name: 'Ultimi 30 giorni' })).toHaveFocus();
    act(() => screen.getByRole('button', { name: 'Applica periodo' }).focus());
    await userEvent.tab();
    expect(screen.getByRole('button', { name: 'Fuori' })).toHaveFocus();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(onApply).not.toHaveBeenCalled();
  });

  it('resets an open draft and updates the label when the applied period changes externally', async () => {
    const onApply = vi.fn();
    const { rerender } = renderWithProviders(<ActivityPeriod window={period} onApply={onApply} />);
    await openPicker();
    setDates('2025-01-01', '2026-10-07');
    await userEvent.click(screen.getByRole('button', { name: 'Applica periodo' }));
    rerender(
      <ActivityPeriod window={{ from: '2026-10-02', to: '2026-10-03' }} onApply={onApply} />,
    );
    expect(trigger()).toHaveAccessibleName('Periodo: 2 ott 2026 – 3 ott 2026');
    expect(screen.getByLabelText('Dal')).toHaveValue('2026-10-02');
    expect(screen.getByLabelText('Al')).toHaveValue('2026-10-03');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(onApply).not.toHaveBeenCalled();
  });

  it('removes document listeners when an open picker is unmounted', async () => {
    const remove = vi.spyOn(document, 'removeEventListener');
    const { unmount } = renderWithProviders(<ActivityPeriod window={period} onApply={vi.fn()} />);
    await openPicker();
    unmount();
    expect(remove).toHaveBeenCalledWith('pointerdown', expect.any(Function));
    expect(remove).toHaveBeenCalledWith('keydown', expect.any(Function));
    remove.mockRestore();
  });
});
