'use client';

import { CalendarDays, Check, ChevronDown } from 'lucide-react';
import { useFormatter, useTranslations } from 'next-intl';
import { useEffect, useId, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import type { ActivityWindow } from '@/lib/activity/service';
import { validateActivityWindow } from '@/lib/activity/summary';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';

const presets = [
  { days: 7, label: 'last7' },
  { days: 30, label: 'last30' },
  { days: 90, label: 'last90' },
] as const;

type ActivityPeriodProps = {
  window: ActivityWindow;
  onApply: (window: ActivityWindow) => void;
};

function matchesPreset(window: ActivityWindow, days: number) {
  return window.from === utcDaysAgo(days - 1) && window.to === utcToday();
}

function PeriodOptions({
  window,
  onApply,
  onCancel,
  id,
}: ActivityPeriodProps & { onCancel: () => void; id: string }) {
  const t = useTranslations('activity');
  const [draft, setDraft] = useState(window);
  const [invalidWindow, setInvalidWindow] = useState(false);
  const errorId = `${id}-error`;

  return (
    <>
      <div className="flex flex-col gap-1 p-2" role="group" aria-label={t('quickPeriod')}>
        {presets.map(({ days, label }) => (
          <Button
            key={days}
            variant="ghost"
            size="sm"
            className="justify-between"
            aria-pressed={matchesPreset(window, days)}
            onClick={() => onApply({ from: utcDaysAgo(days - 1), to: utcToday() })}
          >
            {t(label)}
            {matchesPreset(window, days) && <Check aria-hidden="true" className="size-4" />}
          </Button>
        ))}
      </div>
      <form
        aria-label={t('customPeriod')}
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          if (!validateActivityWindow(draft.from, draft.to)) {
            setInvalidWindow(true);
            return;
          }
          onApply(draft);
        }}
        className="flex flex-col gap-3 border-t border-border p-4"
      >
        <p className="text-sm font-medium">{t('customPeriod')}</p>
        <div className="grid grid-cols-2 gap-3">
          <Field id={`${id}-from`} label={t('from')}>
            {(control) => (
              <Input
                {...control}
                type="date"
                className="h-9 min-w-0 px-2 text-sm"
                value={draft.from}
                aria-invalid={invalidWindow || undefined}
                aria-describedby={invalidWindow ? errorId : undefined}
                onChange={(event) => setDraft({ ...draft, from: event.target.value })}
              />
            )}
          </Field>
          <Field id={`${id}-to`} label={t('to')}>
            {(control) => (
              <Input
                {...control}
                type="date"
                className="h-9 min-w-0 px-2 text-sm"
                value={draft.to}
                aria-invalid={invalidWindow || undefined}
                aria-describedby={invalidWindow ? errorId : undefined}
                onChange={(event) => setDraft({ ...draft, to: event.target.value })}
              />
            )}
          </Field>
        </div>
        {invalidWindow && (
          <p id={errorId} role="alert" className="text-sm text-danger">
            {t('windowError')}
          </p>
        )}
        <p className="text-xs leading-relaxed text-ink-muted">{t('windowHint')}</p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={onCancel}>
            {t('cancelPeriod')}
          </Button>
          <Button type="submit" size="sm">
            {t('apply')}
          </Button>
        </div>
      </form>
    </>
  );
}

export function ActivityPeriod({ window, onApply }: ActivityPeriodProps) {
  const t = useTranslations('activity');
  const format = useFormatter();
  const id = useId();
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const selectedPreset = presets.find(({ days }) => matchesPreset(window, days));
  const dateOptions = { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' } as const;
  const label = selectedPreset
    ? t(selectedPreset.label)
    : `${format.dateTime(new Date(`${window.from}T00:00:00Z`), dateOptions)} – ${format.dateTime(new Date(`${window.to}T00:00:00Z`), dateOptions)}`;

  function close() {
    setOpen(false);
    triggerRef.current?.focus();
  }

  useEffect(() => {
    if (!open) return;
    panelRef.current?.querySelector<HTMLButtonElement>('button')?.focus();

    function handlePointerDown(event: PointerEvent) {
      if (event.target instanceof Node && !rootRef.current?.contains(event.target)) {
        setOpen(false);
      }
    }

    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.preventDefault();
        setOpen(false);
        triggerRef.current?.focus();
      }
    }

    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  return (
    <div
      ref={rootRef}
      className="relative ml-auto w-fit max-w-full self-end"
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
      }}
    >
      <Button
        ref={triggerRef}
        variant="secondary"
        size="sm"
        className="max-w-full"
        aria-label={`${t('period')}: ${label}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => setOpen(!open)}
      >
        <CalendarDays aria-hidden="true" className="size-4 shrink-0" />
        <span className="truncate">{label}</span>
        <ChevronDown aria-hidden="true" className="size-4 shrink-0" />
      </Button>
      {open && (
        <div
          ref={panelRef}
          id={id}
          role="dialog"
          aria-label={t('period')}
          className="absolute right-0 z-30 mt-2 w-[min(22rem,calc(100vw-2rem))] overflow-hidden rounded-xl border border-border bg-surface text-ink shadow-xl"
        >
          <PeriodOptions
            key={`${window.from}:${window.to}`}
            id={id}
            window={window}
            onCancel={close}
            onApply={(next) => {
              close();
              onApply(next);
            }}
          />
        </div>
      )}
    </div>
  );
}
