'use client';

import { useTranslations } from 'next-intl';
import { FileText, Folder, Plus, Search } from 'lucide-react';
import { workspaceEntryLabel } from '@/lib/filesystem/paths';
import type { WorkspaceFile } from '@/lib/filesystem/schemas';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';

export type DirectoryListingProps = {
  entries: NonNullable<WorkspaceFile['entries']>;
  search: string;
  onSearchChange: (value: string) => void;
  onOpen: (entry: NonNullable<WorkspaceFile['entries']>[number]) => void;
  onCreateFile: () => void;
  onCreateSkill: () => void;
  disabled: boolean;
  searchLabel: string;
  searchPlaceholder: string;
  emptyText: string;
  addFileLabel: string;
  addSkillLabel: string;
  folderTitle: string;
  currentOnly: string;
};

export function DirectoryListing({
  entries,
  search,
  onSearchChange,
  onOpen,
  onCreateFile,
  onCreateSkill,
  disabled,
  searchLabel,
  searchPlaceholder,
  emptyText,
  addFileLabel,
  addSkillLabel,
  folderTitle,
  currentOnly,
}: DirectoryListingProps) {
  const t = useTranslations('filesystem');
  return (
    <section aria-label={folderTitle} className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Field id="filesystem-search" label={searchLabel}>
          {(control) => (
            <div className="relative w-full min-w-60 sm:w-80">
              <Search
                aria-hidden="true"
                className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-ink-muted"
              />
              <Input
                {...control}
                value={search}
                onChange={(event) => onSearchChange(event.currentTarget.value)}
                placeholder={searchPlaceholder}
                className="ps-9"
              />
            </div>
          )}
        </Field>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onClick={onCreateFile} disabled={disabled}>
            <Plus aria-hidden="true" className="size-4" />
            {addFileLabel}
          </Button>
          <Button size="sm" variant="secondary" onClick={onCreateSkill} disabled={disabled}>
            <Plus aria-hidden="true" className="size-4" />
            {addSkillLabel}
          </Button>
        </div>
      </div>
      {entries.length === 0 ? (
        <p className="rounded-lg border border-border bg-surface-muted px-4 py-5 text-sm leading-relaxed text-ink-muted">
          {emptyText}
        </p>
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {entries.map((entry) => (
            <li key={entry.path}>
              <button
                type="button"
                onClick={() => onOpen(entry)}
                disabled={disabled}
                className="flex min-h-12 w-full items-center gap-3 px-3 py-2.5 text-start hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent"
              >
                {entry.type === 'directory' ? (
                  <Folder aria-hidden="true" className="size-4 shrink-0 text-accent" />
                ) : (
                  <FileText aria-hidden="true" className="size-4 shrink-0 text-ink-muted" />
                )}
                <span className="min-w-0 flex-1 break-words text-sm font-medium text-ink">
                  {workspaceEntryLabel(entry.path, entry.name, t('wikiPages'))}
                </span>
                <span className="shrink-0 text-xs text-ink-muted">
                  {entry.type === 'directory' ? t('types.folder') : t('types.file')}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <p className="text-xs leading-relaxed text-ink-muted">{currentOnly}</p>
    </section>
  );
}
