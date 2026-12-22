'use client';

import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/cn';

export type ModelSelectChoice = {
  id: string;
  label: string;
  deprecated: boolean;
};

type ModelSelectProps = {
  id: string;
  label: string;
  hint?: string;
  error?: string;
  value: string;
  options: readonly ModelSelectChoice[];
  searchPlaceholder: string;
  emptyLabel: string;
  onChange: (id: string) => void;
  allowCustomValue?: boolean;
  formatCustomLabel?: (query: string) => string;
};

export function ModelSelect({
  id,
  label,
  hint,
  error,
  value,
  options,
  searchPlaceholder,
  emptyLabel,
  onChange,
  allowCustomValue = false,
  formatCustomLabel,
}: ModelSelectProps) {
  const listboxId = `${id}-listbox`;
  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listboxRef = useRef<HTMLUListElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(-1);

  const selectedOption = options.find((option) => option.id === value);
  const selectedLabel = selectedOption === undefined ? '' : selectedOption.label;

  const visibleOptions = useMemo(() => {
    const trimmed = query.trim();
    const normalized = trimmed.toLowerCase();
    const filtered =
      normalized === ''
        ? [...options]
        : options.filter(
            (option) =>
              option.label.toLowerCase().includes(normalized) ||
              option.id.toLowerCase().includes(normalized),
          );
    if (
      allowCustomValue &&
      trimmed !== '' &&
      !options.some((option) => option.id.toLowerCase() === normalized)
    ) {
      filtered.push({
        id: trimmed,
        label: formatCustomLabel === undefined ? trimmed : formatCustomLabel(trimmed),
        deprecated: false,
      });
    }
    return filtered;
  }, [allowCustomValue, formatCustomLabel, options, query]);

  const activeId =
    activeIndex >= 0 && activeIndex < visibleOptions.length
      ? `${listboxId}-option-${activeIndex}`
      : undefined;

  useEffect(() => {
    if (activeId === undefined) {
      return;
    }
    document.getElementById(activeId)?.scrollIntoView?.({ block: 'nearest' });
  }, [activeId]);

  useEffect(() => {
    if (!open) {
      return;
    }
    listboxRef.current?.scrollIntoView?.({ block: 'nearest' });
  }, [open, visibleOptions.length]);

  function openList() {
    if (open) {
      return;
    }
    const selectedIndex = options.findIndex((option) => option.id === value);
    setActiveIndex(selectedIndex >= 0 ? selectedIndex : 0);
    setOpen(true);
    setQuery('');
  }

  function closeList() {
    setOpen(false);
    setQuery('');
    setActiveIndex(-1);
  }

  function choose(option: ModelSelectChoice) {
    onChange(option.id);
    closeList();
    inputRef.current?.focus();
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      if (!open) {
        openList();
        return;
      }
      if (visibleOptions.length > 0) {
        setActiveIndex((current) => (current + 1) % visibleOptions.length);
      }
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      if (!open) {
        openList();
        return;
      }
      if (visibleOptions.length > 0) {
        setActiveIndex((current) => (current - 1 + visibleOptions.length) % visibleOptions.length);
      }
      return;
    }
    if (event.key === 'Enter') {
      if (!open) {
        event.preventDefault();
        openList();
        return;
      }
      const option = visibleOptions[activeIndex];
      if (option !== undefined) {
        event.preventDefault();
        choose(option);
      }
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      closeList();
      return;
    }
    if (event.key === 'Tab') {
      closeList();
    }
  }

  useEffect(() => {
    if (!open) {
      return;
    }
    function handlePointerDown(event: PointerEvent) {
      if (event.target instanceof Node && !rootRef.current?.contains(event.target)) {
        closeList();
      }
    }
    document.addEventListener('pointerdown', handlePointerDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
    };
  }, [open]);

  return (
    <div
      ref={rootRef}
      className="relative min-w-0"
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) {
          closeList();
        }
      }}
    >
      <Field id={id} label={label} hint={hint} error={error}>
        {(control) => (
          <Input
            {...control}
            ref={inputRef}
            role="combobox"
            aria-expanded={open}
            aria-controls={open ? listboxId : undefined}
            aria-activedescendant={activeId}
            aria-autocomplete="list"
            autoComplete="off"
            placeholder={searchPlaceholder}
            value={open ? query : selectedLabel}
            onChange={(event) => {
              setQuery(event.target.value);
              setActiveIndex(0);
              setOpen(true);
            }}
            onFocus={openList}
            onClick={openList}
            onKeyDown={handleKeyDown}
          />
        )}
      </Field>
      {open && (
        <ul
          id={listboxId}
          ref={listboxRef}
          role="listbox"
          aria-label={label}
          className="absolute left-0 z-30 mt-2 max-h-72 w-[min(26rem,calc(100vw-2rem))] max-w-full overflow-y-auto rounded-xl border border-border bg-surface p-1 text-ink shadow-xl"
        >
          {visibleOptions.length === 0 ? (
            <li role="presentation" className="px-3 py-2 text-sm text-ink-muted">
              {emptyLabel}
            </li>
          ) : (
            visibleOptions.map((option, index) => (
              <li
                key={option.id === '' ? 'default' : option.id}
                id={`${listboxId}-option-${index}`}
                role="option"
                aria-selected={option.id === value}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => choose(option)}
                className={cn(
                  'flex min-h-11 cursor-pointer items-center rounded-lg px-3 py-2 text-sm',
                  index === activeIndex ? 'bg-surface-muted' : 'hover:bg-surface-muted',
                  option.id === value && 'font-medium text-accent',
                )}
              >
                <span className="min-w-0 flex-1 break-words">{option.label}</span>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  );
}
