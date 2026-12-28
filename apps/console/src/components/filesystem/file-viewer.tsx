'use client';

import { Download, Save } from 'lucide-react';
import type { FileContentError } from '@/lib/filesystem/paths';
import type { WorkspaceFile } from '@/lib/filesystem/schemas';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Textarea } from '@/components/ui/textarea';

export type FileViewerProps = {
  file: WorkspaceFile;
  textFile: boolean;
  content: string;
  dirty: boolean;
  pending: boolean;
  contentError: FileContentError | null;
  serverContentError?: string;
  onContentChange: (value: string) => void;
  onSave: () => void;
  onDownload: () => void;
  onDelete: () => void;
  canDelete: boolean;
  labels: {
    editor: string;
    editorHint?: string;
    readOnly: string;
    save: string;
    saving: string;
    download: string;
    delete: string;
    dirty: string;
    saved: string;
    errors: Record<FileContentError, string>;
  };
};

export function FileViewer({
  file,
  textFile,
  content,
  dirty,
  pending,
  contentError,
  serverContentError,
  onContentChange,
  onSave,
  onDownload,
  onDelete,
  canDelete,
  labels,
}: FileViewerProps) {
  return (
    <section className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="min-w-0 break-all text-base font-semibold text-ink">{file.name}</h3>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onClick={onDownload} disabled={pending}>
            <Download aria-hidden="true" className="size-4" />
            {labels.download}
          </Button>
          {canDelete && (
            <Button size="sm" variant="danger" onClick={onDelete} disabled={pending}>
              {labels.delete}
            </Button>
          )}
        </div>
      </div>
      {textFile ? (
        <>
          <Field
            id="filesystem-editor"
            label={labels.editor}
            hint={labels.editorHint}
            error={
              serverContentError ??
              (contentError !== null ? labels.errors[contentError] : undefined)
            }
          >
            {(control) => (
              <Textarea
                {...control}
                value={content}
                onChange={(event) => onContentChange(event.currentTarget.value)}
                rows={18}
                spellCheck={false}
                disabled={pending}
                className="min-h-72 resize-y font-mono text-base leading-relaxed sm:text-sm"
              />
            )}
          </Field>
          {contentError !== null && contentError !== 'skillDescriptionRequired' && (
            <p role="alert" className="text-sm text-danger">
              {labels.errors[contentError]}
            </p>
          )}
          <p role="status" className="text-sm text-ink-muted">
            {dirty ? labels.dirty : labels.saved}
          </p>
          <div className="flex justify-end">
            <Button onClick={onSave} disabled={pending || !dirty || contentError !== null}>
              <Save aria-hidden="true" className="size-4" />
              {pending ? labels.saving : labels.save}
            </Button>
          </div>
        </>
      ) : (
        <p className="rounded-lg border border-border bg-surface-muted px-4 py-5 text-sm leading-relaxed text-ink-muted">
          {labels.readOnly}
        </p>
      )}
    </section>
  );
}
