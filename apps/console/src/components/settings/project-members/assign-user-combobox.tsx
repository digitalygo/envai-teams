'use client';

import { useTranslations } from 'next-intl';
import {
  useId,
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
} from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { matchCandidates, type AssignCandidate } from '@/lib/project-members/access';

export type AssignUserComboboxProps = {
  candidates: readonly AssignCandidate[];
  status: 'loading' | 'ready' | 'error';
  busy: boolean;
  onAssign: (candidate: AssignCandidate) => void;
};

export function AssignUserCombobox({
  candidates,
  status,
  busy,
  onAssign,
}: AssignUserComboboxProps) {
  const t = useTranslations('projectMembers');
  const baseId = useId();
  const inputId = `${baseId}-input`;
  const listboxId = `${baseId}-listbox`;
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<AssignCandidate | null>(null);
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(-1);
  const activeOptionRef = useRef<HTMLLIElement | null>(null);

  const selectedCurrent =
    selected === null
      ? null
      : (candidates.find((candidate) => candidate.userId === selected.userId) ?? null);
  const visibleQuery =
    (selected !== null && selectedCurrent === null) || status === 'error' ? '' : query;
  const matches = useMemo(
    () => (status === 'ready' ? matchCandidates(candidates, visibleQuery) : []),
    [candidates, visibleQuery, status],
  );
  const ready = status === 'ready' && !busy;
  const trimmedQuery = visibleQuery.trim();
  const listOpen = open && ready && trimmedQuery !== '';
  const active = listOpen && activeIndex >= 0 ? Math.min(activeIndex, matches.length - 1) : -1;
  const activeOption = active >= 0 ? matches[active] : undefined;
  const statusMessage =
    status === 'loading'
      ? t('assign.loading')
      : status === 'error'
        ? t('assign.error')
        : listOpen && matches.length === 0
          ? t('assign.noResults')
          : '';

  useEffect(() => {
    if (!listOpen) {
      return;
    }
    const option = activeOptionRef.current;
    if (option === null || typeof option.scrollIntoView !== 'function') {
      return;
    }
    option.scrollIntoView({ block: 'nearest' });
  }, [active, listOpen]);

  function selectCandidate(candidate: AssignCandidate | null) {
    if (candidate === null || !ready) {
      return;
    }
    setSelected(candidate);
    setQuery(candidate.name ?? candidate.email ?? candidate.userId);
    setOpen(false);
    setActiveIndex(-1);
  }

  function handleTextChange(value: string) {
    setQuery(value);
    setSelected(null);
    setActiveIndex(-1);
    setOpen(value.trim() !== '' && status === 'ready');
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      if (!ready || trimmedQuery === '') {
        return;
      }
      setOpen(true);
      setActiveIndex((current) => (current < 0 ? 0 : Math.min(current + 1, matches.length - 1)));
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      if (!ready || trimmedQuery === '') {
        return;
      }
      setOpen(true);
      setActiveIndex((current) => (current <= 0 ? 0 : current - 1));
      return;
    }
    if (event.key === 'Enter') {
      if (listOpen) {
        event.preventDefault();
        if (activeOption !== undefined) {
          selectCandidate(activeOption);
        } else if (matches.length === 1) {
          selectCandidate(matches[0] ?? null);
        }
      }
      return;
    }
    if (event.key === 'Escape') {
      if (listOpen) {
        event.preventDefault();
        setOpen(false);
        return;
      }
      if (query !== '') {
        event.preventDefault();
        handleTextChange('');
      }
      return;
    }
    if (event.key === 'Tab') {
      setOpen(false);
    }
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (selectedCurrent === null || !ready) {
      return;
    }
    onAssign(selectedCurrent);
  }

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-3">
      <Field id={inputId} label={t('assign.fieldLabel')} hint={t('assign.hint')}>
        {(control) => (
          <Input
            {...control}
            role="combobox"
            type="text"
            autoComplete="off"
            placeholder={t('assign.placeholder')}
            value={visibleQuery}
            disabled={!ready}
            aria-expanded={listOpen}
            aria-controls={listboxId}
            aria-autocomplete="list"
            aria-activedescendant={
              activeOption === undefined ? undefined : `${baseId}-option-${active}`
            }
            onChange={(event) => handleTextChange(event.target.value)}
            onKeyDown={handleKeyDown}
            onBlur={() => setOpen(false)}
          />
        )}
      </Field>
      <p role="status" className={statusMessage === '' ? 'sr-only' : 'text-sm text-ink-muted'}>
        {statusMessage}
      </p>
      {listOpen && (
        <ul
          id={listboxId}
          role="listbox"
          aria-label={t('assign.listLabel')}
          className="flex max-h-60 flex-col overflow-y-auto rounded-lg border border-border bg-surface"
        >
          {matches.map((candidate, index) => {
            const displayName = candidate.name ?? candidate.email ?? candidate.userId;
            return (
              <li
                key={candidate.userId}
                id={`${baseId}-option-${index}`}
                role="option"
                aria-selected={selectedCurrent?.userId === candidate.userId}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => selectCandidate(candidate)}
                ref={index === active ? activeOptionRef : undefined}
                className={`flex cursor-pointer flex-col gap-0.5 px-3.5 py-2 text-sm ${
                  index === active ? 'bg-surface-muted' : ''
                }`}
              >
                <span className="font-medium text-ink">{displayName}</span>
                {candidate.name !== null && candidate.email !== null && (
                  <span className="break-all text-ink-muted">{candidate.email}</span>
                )}
              </li>
            );
          })}
        </ul>
      )}
      <div className="flex flex-wrap justify-end">
        <Button type="submit" disabled={selectedCurrent === null || !ready}>
          {busy ? t('assign.pending') : t('assign.submit')}
        </Button>
      </div>
    </form>
  );
}
