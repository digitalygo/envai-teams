'use client';

import { Check, ChevronDown } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';

export type MultiSelectOption = {
  value: string;
  label: string;
  secondary?: string;
};

export type MultiSelectProps = {
  id: string;
  label: string;
  options: MultiSelectOption[];
  selected: string[];
  onChange: (selected: string[]) => void;
  loading?: boolean;
  error?: boolean;
  onRetry?: () => void;
  emptySelectionLabel?: string;
  keepOptionsVisible?: boolean;
  loadingLabel?: string;
  errorLabel?: string;
};

const searchThreshold = 8;

export function multiSelectOptions(args: {
  entries: MultiSelectOption[];
  selected: string[];
  missingLabel: (value: string) => string;
}): MultiSelectOption[] {
  const uniqueEntries = [...new Map(args.entries.map((entry) => [entry.value, entry])).values()];
  const known = new Set(uniqueEntries.map((entry) => entry.value));
  const missing: MultiSelectOption[] = args.selected
    .filter((value) => !known.has(value))
    .map((value) => ({ value, label: args.missingLabel(value) }));
  const all = [...uniqueEntries, ...missing];
  const labelCounts = new Map<string, number>();
  for (const entry of all) {
    labelCounts.set(entry.label, (labelCounts.get(entry.label) ?? 0) + 1);
  }
  return all.map((entry) =>
    (labelCounts.get(entry.label) ?? 0) > 1 && entry.secondary !== undefined
      ? entry
      : { value: entry.value, label: entry.label },
  );
}

export function MultiSelect({
  id,
  label,
  options,
  selected,
  onChange,
  loading = false,
  error = false,
  onRetry,
  emptySelectionLabel,
  keepOptionsVisible = false,
  loadingLabel,
  errorLabel,
}: MultiSelectProps) {
  const t = useTranslations('activity');
  const panelId = `${id}-panel`;
  const searchId = `${id}-search`;
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const internalPressRef = useRef(false);
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const withSearch = options.length > searchThreshold;
  const visibleOptions = useMemo(() => {
    const query = search.trim().toLowerCase();
    return query === ''
      ? options
      : options.filter((option) => option.label.toLowerCase().includes(query));
  }, [options, search]);

  const triggerLabel =
    selected.length === 0
      ? (emptySelectionLabel ?? t('multiNone'))
      : selected.length === 1
        ? (options.find((option) => option.value === selected[0])?.label ??
          t('multiUnavailableName'))
        : t('multiCount', { count: selected.length });

  function close() {
    setOpen(false);
    triggerRef.current?.focus();
  }

  function markInternalPress() {
    internalPressRef.current = true;
    window.setTimeout(() => {
      internalPressRef.current = false;
    }, 0);
  }

  function toggle(value: string) {
    onChange(
      selected.includes(value)
        ? selected.filter((candidate) => candidate !== value)
        : [...selected, value],
    );
  }

  useEffect(() => {
    if (!open) return;
    panelRef.current?.querySelector<HTMLInputElement>('input')?.focus();
    panelRef.current?.scrollIntoView?.({ block: 'nearest' });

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
      className="relative min-w-0"
      onPointerDown={markInternalPress}
      onMouseDown={markInternalPress}
      onBlur={(event) => {
        if (event.currentTarget.contains(event.relatedTarget)) return;
        if (internalPressRef.current) return;
        setOpen(false);
      }}
    >
      <Field id={id} label={label}>
        {(control) => (
          <Button
            ref={triggerRef}
            {...control}
            variant="secondary"
            className="w-full max-w-full justify-between"
            aria-haspopup="dialog"
            aria-expanded={open}
            aria-controls={open ? panelId : undefined}
            onClick={() => (open ? close() : setOpen(true))}
          >
            <span className="truncate">{triggerLabel}</span>
            <ChevronDown aria-hidden="true" className="size-4 shrink-0" />
          </Button>
        )}
      </Field>
      {open && (
        <div
          ref={panelRef}
          id={panelId}
          role="dialog"
          aria-label={label}
          className="absolute left-0 z-30 mt-2 w-[min(22rem,calc(100vw-2rem))] max-w-full overflow-hidden rounded-xl border border-border bg-surface text-ink shadow-xl"
        >
          {withSearch && (
            <div className="border-b border-border p-2">
              <Field id={searchId} label={t('multiSearch')} labelHidden>
                {(control) => (
                  <Input
                    {...control}
                    type="search"
                    className="h-9 px-2 text-sm"
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                  />
                )}
              </Field>
            </div>
          )}
          <div role="group" aria-label={label} className="max-h-72 overflow-y-auto p-1">
            {loading ? (
              <p role="status" className="px-3 py-2 text-sm text-ink-muted">
                {loadingLabel ?? t('multiLoading')}
              </p>
            ) : error ? (
              <div className="flex flex-col items-start gap-2 px-3 py-2">
                <p role="alert" className="text-sm text-danger">
                  {errorLabel ?? t('multiError')}
                </p>
                <Button variant="secondary" size="sm" onClick={onRetry}>
                  {t('multiRetry')}
                </Button>
              </div>
            ) : null}
            {(keepOptionsVisible || (!loading && !error)) &&
              visibleOptions.map((option) => {
                const checked = selected.includes(option.value);
                return (
                  <label
                    key={option.value}
                    className="relative flex min-h-11 cursor-pointer items-center gap-3 rounded-lg px-3 py-2 text-sm hover:bg-surface-muted"
                  >
                    <input
                      type="checkbox"
                      className="absolute inset-0 h-full w-full cursor-pointer appearance-none rounded-lg border-0 bg-transparent p-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset"
                      checked={checked}
                      onChange={() => toggle(option.value)}
                    />
                    <span className="pointer-events-none min-w-0 flex-1">
                      <span className="block break-words text-ink">{option.label}</span>
                      {option.secondary !== undefined && (
                        <span className="block text-xs text-ink-muted">{option.secondary}</span>
                      )}
                    </span>
                    <span
                      aria-hidden="true"
                      className="pointer-events-none flex size-4 shrink-0 items-center justify-center"
                    >
                      {checked && <Check className="size-4 text-accent" />}
                    </span>
                  </label>
                );
              })}
            {!loading && !error && visibleOptions.length === 0 && (
              <p role="status" className="px-3 py-2 text-sm text-ink-muted">
                {t('multiEmpty')}
              </p>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
