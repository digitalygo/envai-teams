'use client';

import { ArrowDown, ArrowUp, Bot, Square } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import type { ChatState } from '@/lib/test-chat/reducer';
import { ChatTurn } from './chat-turn';

export type ChatConversationProps = {
  teamName: string;
  transcript: ChatState | null;
  draft: string;
  onDraftChange: (draft: string) => void;
  onSend: (draft: string, options?: { anonymize?: boolean }) => Promise<boolean>;
  onStop: () => Promise<boolean>;
  canSend: boolean;
  canStop: boolean;
  active: boolean;
  pendingMessage: string | null;
  pendingProtectedTurn?: boolean;
  canAnonymize?: boolean;
  anonymize?: boolean;
  onAnonymizeChange?: (anonymize: boolean) => void;
  canReveal?: boolean;
  revealEpoch?: number;
  onRevealDictionary?: (turnId: string, signal: AbortSignal) => Promise<Record<string, string>>;
};

export function ChatConversation({
  teamName,
  transcript,
  draft,
  onDraftChange,
  onSend,
  onStop,
  canSend,
  canStop,
  active,
  pendingMessage,
  pendingProtectedTurn = false,
  canAnonymize = false,
  anonymize = false,
  onAnonymizeChange,
  canReveal = false,
  revealEpoch = 0,
  onRevealDictionary,
}: ChatConversationProps) {
  const t = useTranslations('testChat');
  const viewport = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const composer = useRef<HTMLTextAreaElement>(null);
  const following = useRef(true);
  const sending = useRef(false);
  const latestDraft = useRef(draft);
  const mounted = useRef(true);
  const [showLatest, setShowLatest] = useState(false);

  useEffect(() => {
    latestDraft.current = draft;
  }, [draft]);
  useEffect(() => {
    mounted.current = true;
    composer.current?.focus();
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    const follow = () => {
      if (following.current && viewport.current !== null)
        viewport.current.scrollTop = viewport.current.scrollHeight;
    };
    follow();
    if (typeof ResizeObserver === 'undefined' || content.current === null) return;
    const observer = new ResizeObserver(follow);
    observer.observe(content.current);
    return () => observer.disconnect();
  }, [transcript, pendingMessage]);

  const anonymizeUnsupported = anonymize && !canAnonymize;
  const sendAllowed = canSend && !anonymizeUnsupported;

  const send = async () => {
    if (sending.current || !sendAllowed || draft.trim() === '') return;
    sending.current = true;
    const submitted = draft;
    try {
      const accepted = anonymize
        ? await onSend(submitted, { anonymize: true })
        : await onSend(submitted);
      if (accepted) {
        if (!mounted.current) return;
        if (latestDraft.current === submitted) onDraftChange('');
        following.current = true;
        setShowLatest(false);
        if (viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight;
        composer.current?.focus();
      }
    } finally {
      sending.current = false;
    }
  };

  return (
    <div className="flex min-h-[30rem] flex-col rounded-2xl border border-border bg-surface">
      <div
        ref={viewport}
        role="region"
        aria-label={t('conversation')}
        tabIndex={0}
        onScroll={() => {
          const element = viewport.current;
          if (!element) return;
          following.current = element.scrollHeight - element.scrollTop - element.clientHeight < 48;
          setShowLatest(!following.current);
        }}
        className="h-[min(56vh,42rem)] min-h-72 overflow-y-auto overscroll-contain rounded-t-2xl px-4 py-6 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent sm:px-8"
      >
        <div ref={content} className="mx-auto flex max-w-3xl flex-col gap-10">
          {(transcript?.turns.length ?? 0) === 0 &&
            pendingMessage === null &&
            !pendingProtectedTurn && (
              <div className="flex min-h-52 flex-col items-center justify-center gap-3 text-center">
                <div className="flex size-12 items-center justify-center rounded-2xl bg-accent-soft text-accent">
                  <Bot aria-hidden="true" size={24} />
                </div>
                <h2 className="font-semibold">{t('emptyTitle', { name: teamName })}</h2>
                <p className="max-w-sm text-sm leading-relaxed text-ink-muted">{t('emptyBody')}</p>
              </div>
            )}
          {transcript?.turns.map((turn) => (
            <ChatTurn
              key={turn.id}
              turn={turn}
              teamName={teamName}
              canReveal={canReveal}
              revealEpoch={revealEpoch}
              onRevealDictionary={onRevealDictionary}
            />
          ))}
          {pendingMessage !== null && (
            <p className="ml-auto max-w-[88%] rounded-2xl bg-surface-muted px-5 py-3 text-sm whitespace-pre-wrap break-words">
              {pendingMessage}
              <span className="mt-2 block text-xs text-ink-muted">{t('sending')}</span>
            </p>
          )}
          {pendingMessage === null && pendingProtectedTurn && (
            <p
              role="status"
              className="ml-auto max-w-[88%] rounded-2xl bg-surface-muted px-5 py-3 text-sm text-ink-muted"
            >
              {t('privacy.sendingProtected')}
            </p>
          )}
        </div>
      </div>
      <div className="border-t border-border p-3 sm:p-5">
        {showLatest && (
          <div className="mb-3 flex justify-center">
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                following.current = true;
                setShowLatest(false);
                if (viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight;
              }}
            >
              <ArrowDown size={14} aria-hidden="true" />
              {t('latest')}
            </Button>
          </div>
        )}
        <form
          onSubmit={(event) => {
            event.preventDefault();
            void send();
          }}
          className="mx-auto flex max-w-3xl items-end gap-2 rounded-2xl border border-border bg-page p-2 focus-within:border-accent"
        >
          <label className="sr-only" htmlFor="test-chat-message">
            {t('message')}
          </label>
          <textarea
            ref={composer}
            id="test-chat-message"
            rows={2}
            maxLength={100000}
            value={draft}
            onChange={(event) => {
              latestDraft.current = event.target.value;
              onDraftChange(event.target.value);
            }}
            placeholder={t('placeholder')}
            onKeyDown={(event) => {
              if (
                event.key === 'Enter' &&
                !event.shiftKey &&
                !event.nativeEvent.isComposing &&
                event.keyCode !== 229 &&
                !event.repeat
              ) {
                event.preventDefault();
                void send();
              }
            }}
            className="max-h-48 min-h-16 flex-1 resize-y bg-transparent px-3 py-2 text-sm leading-6 text-ink outline-none placeholder:text-ink-muted"
          />
          {active ? (
            <Button
              aria-label={t('stop')}
              title={t('stop')}
              disabled={!canStop}
              onClick={() => {
                void onStop();
              }}
              className="size-11 shrink-0 rounded-xl p-0"
            >
              <Square size={16} fill="currentColor" aria-hidden="true" />
            </Button>
          ) : (
            <Button
              type="submit"
              aria-label={t('send')}
              title={t('send')}
              disabled={!sendAllowed || draft.trim() === ''}
              className="size-11 shrink-0 rounded-xl p-0"
            >
              <ArrowUp size={19} aria-hidden="true" />
            </Button>
          )}
        </form>
        {(canAnonymize || anonymize) && (
          <div className="mx-auto mt-2.5 flex max-w-3xl flex-col gap-1">
            <label
              htmlFor="test-chat-anonymize"
              className="inline-flex min-h-6 w-fit cursor-pointer items-center gap-2 text-xs font-medium text-ink select-none"
            >
              <input
                id="test-chat-anonymize"
                type="checkbox"
                checked={anonymize}
                disabled={active || !canSend}
                aria-describedby={
                  anonymizeUnsupported
                    ? 'test-chat-anonymize-unavailable'
                    : 'test-chat-anonymize-hint'
                }
                onChange={(event) => onAnonymizeChange?.(event.target.checked)}
                className="size-4 rounded border-border accent-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50"
              />
              <span>{t('anonymizeLabel')}</span>
            </label>
            {anonymizeUnsupported ? (
              <p
                id="test-chat-anonymize-unavailable"
                role="status"
                className="text-xs leading-relaxed text-danger"
              >
                {t('anonymizeUnavailable')}
              </p>
            ) : (
              <p id="test-chat-anonymize-hint" className="text-xs leading-relaxed text-ink-muted">
                {t('anonymizeHint')}
              </p>
            )}
          </div>
        )}
        <p className="mx-auto mt-2 max-w-3xl text-xs leading-relaxed text-ink-muted">
          {t('composerHint')}
        </p>
      </div>
    </div>
  );
}
