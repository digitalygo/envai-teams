'use client';

import { useTranslations } from 'next-intl';
import { Plus, X } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { appendToolEntry, removeToolEntry, renameToolEntry } from '@/lib/agents/agent-form-state';
import type { AgentToolEntry } from '@/lib/agents/schemas';

type AgentToolListProps = {
  idPrefix: string;
  title: string;
  hint: string;
  emptyText: string;
  suggestionsLabel: string;
  entries: readonly AgentToolEntry[];
  suggestions?: readonly string[];
  onChange: (entries: AgentToolEntry[]) => void;
};

export function AgentToolList({
  idPrefix,
  title,
  hint,
  emptyText,
  suggestionsLabel,
  entries,
  suggestions,
  onChange,
}: AgentToolListProps) {
  const t = useTranslations('agents');
  const [draftName, setDraftName] = useState('');
  const titleId = `${idPrefix}-title`;

  const addEntry = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const name = draftName.trim();
    if (name === '') {
      return;
    }
    onChange(appendToolEntry(entries, name));
    setDraftName('');
  };

  const remainingSuggestions = (suggestions ?? []).filter(
    (name) => !entries.some((entry) => entry.name === name),
  );

  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h3 id={titleId} className="text-base font-semibold">
          {title}
        </h3>
        <p className="text-sm leading-relaxed text-ink-muted">{hint}</p>
      </div>
      {entries.length === 0 ? (
        <p className="text-sm text-ink-muted">{emptyText}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {entries.map((entry, index) => (
            <li key={index} className="flex items-center gap-2">
              <Input
                aria-label={t('editor.toolNameLabel')}
                value={entry.name}
                maxLength={255}
                className="max-w-xs font-mono text-base sm:text-sm"
                onChange={(event) => onChange(renameToolEntry(entries, index, event.target.value))}
              />
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('editor.toolRemove', { name: entry.name })}
                onClick={() => onChange(removeToolEntry(entries, index))}
              >
                <X aria-hidden="true" className="size-4" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={addEntry} className="flex items-end gap-2">
        <div className="w-full max-w-xs">
          <Field id={`${idPrefix}-add`} label={t('editor.toolNameLabel')} labelHidden>
            {(control) => (
              <Input
                {...control}
                value={draftName}
                maxLength={255}
                placeholder={t('editor.toolNamePlaceholder')}
                className="font-mono text-base sm:text-sm"
                onChange={(event) => setDraftName(event.target.value)}
              />
            )}
          </Field>
        </div>
        <Button type="submit" variant="secondary" size="sm">
          <Plus aria-hidden="true" className="size-4" />
          {t('editor.toolAdd')}
        </Button>
      </form>
      {remainingSuggestions.length > 0 && (
        <div className="flex flex-col gap-2">
          <p className="text-sm font-medium text-ink">{suggestionsLabel}</p>
          <ul className="flex flex-wrap gap-2">
            {remainingSuggestions.map((name) => (
              <li key={name}>
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => onChange(appendToolEntry(entries, name))}
                >
                  {t('editor.toolAddName', { name })}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
