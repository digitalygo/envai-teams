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
  onSend: (draft: string) => Promise<boolean>;
  onStop: () => Promise<boolean>;
  canSend: boolean;
  canStop: boolean;
  active: boolean;
  pendingMessage: string | null;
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

  const send = async () => {
    if (sending.current || !canSend || draft.trim() === '') return;
    sending.current = true;
    const submitted = draft;
    try {
      if (await onSend(submitted)) {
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
          {(transcript?.turns.length ?? 0) === 0 && pendingMessage === null && (
            <div className="flex min-h-52 flex-col items-center justify-center gap-3 text-center">
              <div className="flex size-12 items-center justify-center rounded-2xl bg-accent-soft text-accent">
                <Bot aria-hidden="true" size={24} />
              </div>
              <h2 className="font-semibold">{t('emptyTitle', { name: teamName })}</h2>
              <p className="max-w-sm text-sm leading-relaxed text-ink-muted">{t('emptyBody')}</p>
            </div>
          )}
          {transcript?.turns.map((turn) => (
            <ChatTurn key={turn.id} turn={turn} teamName={teamName} />
          ))}
          {pendingMessage !== null && (
            <p className="ml-auto max-w-[88%] rounded-2xl bg-surface-muted px-5 py-3 text-sm whitespace-pre-wrap break-words">
              {pendingMessage}
              <span className="mt-2 block text-xs text-ink-muted">{t('sending')}</span>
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
              disabled={!canSend || draft.trim() === ''}
              className="size-11 shrink-0 rounded-xl p-0"
            >
              <ArrowUp size={19} aria-hidden="true" />
            </Button>
          )}
        </form>
        <p className="mx-auto mt-2 max-w-3xl text-xs leading-relaxed text-ink-muted">
          {t('composerHint')}
        </p>
      </div>
    </div>
  );
}
