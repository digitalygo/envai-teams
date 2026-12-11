'use client';

import {
  Bold,
  Code,
  Heading2,
  Italic,
  Link,
  List,
  ListOrdered,
  SquareCode,
  TextQuote,
  type LucideIcon,
} from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useLayoutEffect, useRef, useState } from 'react';
import { Streamdown, type Components } from 'streamdown';
import { Field } from '@/components/ui/field';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/cn';
import { safePromptLink } from '@/lib/markdown/safe-link';
import {
  fenceSelection,
  linkSelection,
  numberedLines,
  prefixLines,
  wrapSelection,
  type MarkdownSelection,
  type MarkdownText,
} from '@/lib/markdown/toolbar';

export type MarkdownEditorProps = {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  hint?: string;
  error?: string;
  disabled?: boolean;
};

type EditorMode = 'write' | 'preview';

type ToolbarAction = {
  key: string;
  label: string;
  icon: LucideIcon;
  run: (value: string, selection: MarkdownSelection) => MarkdownText;
};

const allowedElements = [
  'p',
  'a',
  'strong',
  'em',
  'del',
  'code',
  'pre',
  'ul',
  'ol',
  'li',
  'blockquote',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'hr',
  'br',
  'table',
  'thead',
  'tbody',
  'tr',
  'th',
  'td',
];

const previewTypography =
  'min-w-0 break-words text-sm leading-7 [&_a]:text-accent [&_a]:underline [&_blockquote]:border-l-2 [&_blockquote]:border-border [&_blockquote]:pl-4 [&_h1]:text-xl [&_h2]:text-lg [&_h3]:font-semibold [&_li]:ml-5 [&_ol]:list-decimal [&_pre]:max-w-full [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-surface-muted [&_pre]:p-4 [&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_td]:border [&_td]:border-border [&_td]:p-2 [&_th]:border [&_th]:border-border [&_th]:p-2 [&_ul]:list-disc';

const previewComponents: Components = {
  a: ({ children, href }) =>
    href ? (
      <a href={href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">
        {children}
      </a>
    ) : (
      <span>{children}</span>
    ),
};

export function MarkdownEditor({
  id,
  label,
  value,
  onChange,
  hint,
  error,
  disabled = false,
}: MarkdownEditorProps) {
  const t = useTranslations('markdownEditor');
  const [mode, setMode] = useState<EditorMode>('write');
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const pendingRestoreRef = useRef<MarkdownText | null>(null);

  useLayoutEffect(() => {
    const pending = pendingRestoreRef.current;
    if (pending === null) {
      return;
    }
    if (value !== pending.value) {
      pendingRestoreRef.current = null;
      return;
    }
    pendingRestoreRef.current = null;
    const textarea = textareaRef.current;
    if (textarea === null) {
      return;
    }
    textarea.focus();
    textarea.setSelectionRange(pending.selection.start, pending.selection.end);
  });

  const runEdit = (edit: (value: string, selection: MarkdownSelection) => MarkdownText) => {
    const textarea = textareaRef.current;
    if (textarea === null || disabled) {
      return;
    }
    const next = edit(value, { start: textarea.selectionStart, end: textarea.selectionEnd });
    if (next.value === value) {
      onChange(next.value);
      textarea.focus();
      textarea.setSelectionRange(next.selection.start, next.selection.end);
      return;
    }
    pendingRestoreRef.current = next;
    onChange(next.value);
  };

  const actions: ToolbarAction[] = [
    {
      key: 'heading',
      label: t('toolbarHeading'),
      icon: Heading2,
      run: (v, s) => prefixLines(v, s, '## '),
    },
    {
      key: 'bold',
      label: t('toolbarBold'),
      icon: Bold,
      run: (v, s) => wrapSelection(v, s, '**', '**'),
    },
    {
      key: 'italic',
      label: t('toolbarItalic'),
      icon: Italic,
      run: (v, s) => wrapSelection(v, s, '*', '*'),
    },
    {
      key: 'bulletedList',
      label: t('toolbarBulletedList'),
      icon: List,
      run: (v, s) => prefixLines(v, s, '- '),
    },
    {
      key: 'numberedList',
      label: t('toolbarNumberedList'),
      icon: ListOrdered,
      run: numberedLines,
    },
    {
      key: 'quote',
      label: t('toolbarQuote'),
      icon: TextQuote,
      run: (v, s) => prefixLines(v, s, '> '),
    },
    {
      key: 'inlineCode',
      label: t('toolbarInlineCode'),
      icon: Code,
      run: (v, s) => wrapSelection(v, s, '`', '`'),
    },
    {
      key: 'codeBlock',
      label: t('toolbarCodeBlock'),
      icon: SquareCode,
      run: fenceSelection,
    },
    {
      key: 'link',
      label: t('toolbarLink'),
      icon: Link,
      run: (v, s) => linkSelection(v, s, t('toolbarLinkPlaceholder')),
    },
  ];

  const modes: { key: EditorMode; label: string }[] = [
    { key: 'write', label: t('writeMode') },
    { key: 'preview', label: t('previewMode') },
  ];

  return (
    <Field id={id} label={label} hint={hint} error={error}>
      {(control) => (
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
            <div
              role="group"
              aria-label={t('toolbarLabel')}
              className="flex min-w-0 flex-wrap items-center gap-1"
            >
              {actions.map((action) => (
                <button
                  key={action.key}
                  type="button"
                  title={action.label}
                  aria-label={action.label}
                  disabled={disabled}
                  onClick={() => runEdit(action.run)}
                  className={cn(
                    'inline-flex size-11 items-center justify-center rounded-lg text-ink-muted',
                    'transition-[background-color,color,transform] duration-150',
                    'hover:bg-surface-muted hover:text-ink',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page',
                    'disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-60',
                    'motion-safe:active:scale-[0.96]',
                  )}
                >
                  <action.icon aria-hidden="true" className="size-5" />
                </button>
              ))}
            </div>
            <div
              role="group"
              aria-label={t('modeLabel')}
              className="flex shrink-0 overflow-hidden rounded-lg border border-border"
            >
              {modes.map((candidate) => (
                <button
                  key={candidate.key}
                  type="button"
                  aria-pressed={mode === candidate.key}
                  disabled={disabled}
                  onClick={() => setMode(candidate.key)}
                  className={cn(
                    'h-11 px-4 text-sm font-medium transition-colors duration-150',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent',
                    'disabled:cursor-not-allowed disabled:opacity-60',
                    mode === candidate.key
                      ? 'bg-accent-soft text-ink'
                      : 'bg-surface text-ink-muted hover:bg-surface-muted hover:text-ink',
                  )}
                >
                  {candidate.label}
                </button>
              ))}
            </div>
          </div>
          {mode === 'write' ? (
            <Textarea
              {...control}
              ref={textareaRef}
              rows={14}
              spellCheck={false}
              disabled={disabled}
              value={value}
              onChange={(event) => onChange(event.target.value)}
              className="min-w-0 font-mono text-base leading-relaxed sm:text-sm"
            />
          ) : (
            <div
              role="region"
              aria-label={t('previewLabel')}
              className="max-h-96 min-h-24 min-w-0 overflow-y-auto rounded-lg border border-field-border bg-surface px-3.5 py-2.5"
            >
              {value.trim() === '' ? (
                <p className="text-sm text-ink-muted">{t('previewEmpty')}</p>
              ) : (
                <div className={previewTypography}>
                  <Streamdown
                    mode="static"
                    controls={false}
                    skipHtml
                    remarkRehypeOptions={{ allowDangerousHtml: false }}
                    allowedElements={allowedElements}
                    urlTransform={safePromptLink}
                    components={previewComponents}
                  >
                    {value}
                  </Streamdown>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </Field>
  );
}
