'use client';

import type { FormEvent } from 'react';
import type { FileContentError, validateWorkspaceCreatePath } from '@/lib/filesystem/paths';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';

export type CreateFileMode = 'file' | 'skill' | 'memory';

export type CreateFileFormProps = {
  mode: CreateFileMode;
  path: string;
  content: string;
  skillName: string;
  skillDescription: string;
  skillDescriptionError?: string;
  skillFileHint?: string;
  skillPath: string | null;
  pathError: ReturnType<typeof validateWorkspaceCreatePath>;
  contentError: FileContentError | null;
  serverPathError?: string;
  serverContentError?: string;
  pending: boolean;
  onPathChange: (value: string) => void;
  onContentChange: (value: string) => void;
  onSkillNameChange: (value: string) => void;
  onSkillDescriptionChange: (value: string) => void;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
  onCancel: () => void;
  labels: {
    title: string;
    description: string;
    path: string;
    skillName: string;
    skillDescription: string;
    skillDescriptionHint: string;
    content: string;
    template: string;
    submit: string;
    cancel: string;
    invalidPath: string;
    invalidSkillName: string;
    invalidContent: string;
    pending: string;
  };
};

export function CreateFileForm({
  mode,
  path,
  content,
  skillName,
  skillDescription,
  skillDescriptionError,
  skillFileHint,
  skillPath,
  pathError,
  contentError,
  serverPathError,
  serverContentError,
  pending,
  onPathChange,
  onContentChange,
  onSkillNameChange,
  onSkillDescriptionChange,
  onSubmit,
  onCancel,
  labels,
}: CreateFileFormProps) {
  const canCreate =
    mode === 'skill'
      ? skillPath !== null && contentError === null
      : mode === 'memory'
        ? contentError === null
        : pathError === null && contentError === null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{labels.title}</CardTitle>
        <p className="text-sm leading-relaxed text-ink-muted">{labels.description}</p>
      </CardHeader>
      <CardContent>
        <form className="flex flex-col gap-5" onSubmit={onSubmit}>
          {mode === 'file' && (
            <Field
              id="new-file-path"
              label={labels.path}
              error={
                serverPathError ??
                (path !== '' && pathError !== null ? labels.invalidPath : undefined)
              }
            >
              {(control) => (
                <Input
                  {...control}
                  value={path}
                  onChange={(event) => onPathChange(event.currentTarget.value)}
                  required
                  autoComplete="off"
                  placeholder="/notes/README.md"
                />
              )}
            </Field>
          )}
          {mode === 'skill' && (
            <>
              <Field
                id="new-skill-name"
                label={labels.skillName}
                error={
                  serverPathError ??
                  (skillName.trim() !== '' && skillPath === null
                    ? labels.invalidSkillName
                    : undefined)
                }
              >
                {(control) => (
                  <Input
                    {...control}
                    value={skillName}
                    onChange={(event) => onSkillNameChange(event.currentTarget.value)}
                    required
                    autoComplete="off"
                  />
                )}
              </Field>
              <Field
                id="new-skill-description"
                label={labels.skillDescription}
                hint={labels.skillDescriptionHint}
                error={skillDescriptionError}
              >
                {(control) => (
                  <Textarea
                    {...control}
                    value={skillDescription}
                    onChange={(event) => onSkillDescriptionChange(event.currentTarget.value)}
                    required
                    rows={3}
                  />
                )}
              </Field>
              {skillPath !== null && (
                <p className="break-all text-sm text-ink-muted">{skillPath}</p>
              )}
              <p className="text-sm font-medium text-ink">{labels.template}</p>
              <pre className="overflow-x-auto rounded-lg border border-border bg-surface-muted p-3 text-sm leading-relaxed text-ink">
                {content}
              </pre>
            </>
          )}
          {mode === 'memory' && (
            <pre className="rounded-lg border border-border bg-surface-muted p-3 text-sm leading-relaxed text-ink">
              {content}
            </pre>
          )}
          {mode === 'file' && (
            <Field
              id="new-file-content"
              label={labels.content}
              hint={skillFileHint}
              error={serverContentError}
            >
              {(control) => (
                <Textarea
                  {...control}
                  value={content}
                  onChange={(event) => onContentChange(event.currentTarget.value)}
                  rows={8}
                  required
                  spellCheck={false}
                  className="font-mono text-base leading-relaxed sm:text-sm"
                />
              )}
            </Field>
          )}
          {path !== '' && pathError !== null && mode === 'file' && (
            <p role="alert" className="text-sm text-danger">
              {labels.invalidPath}
            </p>
          )}
          {contentError !== null && skillDescriptionError === undefined && (
            <p role="alert" className="text-sm text-danger">
              {labels.invalidContent}
            </p>
          )}
          <div className="flex flex-wrap gap-3">
            <Button type="submit" disabled={pending || !canCreate}>
              {pending ? labels.pending : labels.submit}
            </Button>
            <Button type="button" variant="secondary" onClick={onCancel} disabled={pending}>
              {labels.cancel}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}
