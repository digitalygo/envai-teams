'use client';

import {
  Bot,
  ChevronDown,
  CircleCheck,
  Eye,
  EyeOff,
  LoaderCircle,
  ShieldAlert,
  ShieldCheck,
  Wrench,
} from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { ChatResponse } from './chat-response';
import { cn } from '@/lib/cn';
import { ChatTransportError } from '@/lib/test-chat/errors';
import {
  isTurnRevealExpansionWithinLimit,
  pickUsedDictionaryEntries,
  restorePlaceholders,
} from '@/lib/test-chat/events';
import type { ChatTurn as Turn } from '@/lib/test-chat/reducer';
import { canRevealTurnOriginals } from '@/lib/test-chat/use-test-chat';

export function ChatTurn({
  turn,
  teamName,
  canReveal = false,
  revealEpoch = 0,
  onRevealDictionary,
}: {
  turn: Turn;
  teamName: string;
  canReveal?: boolean;
  revealEpoch?: number;
  onRevealDictionary?: (turnId: string, signal: AbortSignal) => Promise<Record<string, string>>;
}) {
  const t = useTranslations('testChat');
  const [activityOpen, setActivityOpen] = useState(true);
  const [responseStarted, setResponseStarted] = useState(false);
  const [originals, setOriginals] = useState<Record<string, string> | null>(null);
  const [seenRevealEpoch, setSeenRevealEpoch] = useState(revealEpoch);
  const [revealLoading, setRevealLoading] = useState(false);
  const [revealError, setRevealError] = useState<'notFound' | 'unavailable' | null>(null);
  const revealAbortRef = useRef<AbortController | null>(null);
  const revealSeqRef = useRef(0);
  const revealEpochRef = useRef(revealEpoch);

  useEffect(() => {
    revealEpochRef.current = revealEpoch;
  }, [revealEpoch]);

  if (revealEpoch !== seenRevealEpoch) {
    setSeenRevealEpoch(revealEpoch);
    if (originals !== null) {
      setOriginals(null);
    }
    if (revealLoading) {
      setRevealLoading(false);
    }
  }

  if (!responseStarted && turn.assistant !== '') {
    setResponseStarted(true);
    setActivityOpen(false);
  }
  const active = turn.status === 'running' || turn.status === 'stopping';
  const privacy = turn.privacy?.mode === 'protected' ? turn.privacy : null;
  const suppressProtectedContent = privacy !== null && privacy.status !== 'processed';
  const revealEligible =
    canReveal && onRevealDictionary !== undefined && canRevealTurnOriginals(turn);
  if (!revealEligible && (originals !== null || revealLoading || revealError !== null)) {
    setOriginals(null);
    setRevealLoading(false);
    setRevealError(null);
  }
  const activeOriginals = revealEligible ? originals : null;

  useEffect(() => {
    if (!revealEligible) {
      revealSeqRef.current += 1;
      revealAbortRef.current?.abort();
      revealAbortRef.current = null;
    }
  }, [revealEligible]);

  useEffect(() => {
    return () => {
      revealSeqRef.current += 1;
      revealAbortRef.current?.abort();
      revealAbortRef.current = null;
    };
  }, []);

  const toggleReveal = async () => {
    if (!revealEligible || !onRevealDictionary) {
      return;
    }
    if (activeOriginals !== null) {
      revealSeqRef.current += 1;
      revealAbortRef.current?.abort();
      revealAbortRef.current = null;
      setOriginals(null);
      setRevealLoading(false);
      setRevealError(null);
      return;
    }
    if (revealLoading) {
      return;
    }
    const requestEpoch = revealEpochRef.current;
    const seq = ++revealSeqRef.current;
    revealAbortRef.current?.abort();
    const controller = new AbortController();
    revealAbortRef.current = controller;
    setRevealLoading(true);
    setRevealError(null);
    try {
      const dictionary = await onRevealDictionary(turn.id, controller.signal);
      if (
        seq !== revealSeqRef.current ||
        controller.signal.aborted ||
        requestEpoch !== revealEpochRef.current
      ) {
        if (seq === revealSeqRef.current) {
          setRevealLoading(false);
        }
        return;
      }
      const assistantText =
        turn.status === 'completed' && turn.assistantFinal === true ? turn.assistant : null;
      const minimized = pickUsedDictionaryEntries(
        assistantText === null ? [turn.input] : [turn.input, assistantText],
        dictionary,
      );
      if (!isTurnRevealExpansionWithinLimit(turn.input, assistantText, minimized)) {
        setRevealLoading(false);
        setRevealError('unavailable');
        return;
      }
      setOriginals(minimized);
      setRevealLoading(false);
    } catch (error) {
      const isAuthoritativeUnavailable =
        error instanceof ChatTransportError &&
        (error.kind === 'notFound' || (error.kind === 'unavailable' && error.status === 503));
      if (
        seq !== revealSeqRef.current ||
        controller.signal.aborted ||
        (error instanceof ChatTransportError && error.kind === 'aborted') ||
        (requestEpoch !== revealEpochRef.current && !isAuthoritativeUnavailable)
      ) {
        if (seq === revealSeqRef.current) {
          setRevealLoading(false);
        }
        return;
      }
      setRevealLoading(false);
      setRevealError(
        error instanceof ChatTransportError && error.kind === 'notFound'
          ? 'notFound'
          : 'unavailable',
      );
    } finally {
      if (revealAbortRef.current === controller) {
        revealAbortRef.current = null;
      }
    }
  };

  const members = suppressProtectedContent
    ? []
    : turn.agents.filter((agent) => agent.parentId !== null || agent.role !== 'orchestrator');
  const visibleTools = suppressProtectedContent ? [] : turn.tools;
  const visibleAssistant = suppressProtectedContent ? '' : turn.assistant;
  const canRestoreAssistant =
    turn.status === 'completed' && turn.assistantFinal === true && activeOriginals !== null;
  const activityCount = members.length + visibleTools.length;
  const userText =
    privacy === null
      ? turn.input || t('inputUnavailable')
      : privacy.status === 'pending'
        ? t('privacy.pending')
        : privacy.status === 'preflight_failed'
          ? turn.input || t('privacy.preflightFailedInput')
          : privacy.status === 'unconfirmed'
            ? t('privacy.unconfirmedInput')
            : turn.input === ''
              ? t('inputUnavailable')
              : activeOriginals !== null
                ? restorePlaceholders(turn.input, activeOriginals)
                : turn.input;

  return (
    <div className="flex flex-col gap-7">
      <div className="ml-auto flex max-w-[88%] flex-col items-end gap-1.5">
        <div
          role={turn.source === 'cron' ? 'group' : undefined}
          aria-label={turn.source === 'cron' ? t('scheduledMessage') : undefined}
          className="w-full rounded-2xl rounded-br-md border border-border bg-surface-muted px-5 py-3"
        >
          {turn.source === 'cron' ? (
            <span className="mb-1 block text-xs font-medium text-ink-muted">
              {t('scheduledMessage')}
            </span>
          ) : (
            <span className="sr-only">{t('you')}</span>
          )}
          <p className="text-sm leading-relaxed whitespace-pre-wrap break-words">{userText}</p>
        </div>
        {privacy !== null && (
          <div className="flex flex-col items-end gap-1">
            <div className="flex flex-wrap items-center justify-end gap-2">
              <p
                className={cn(
                  'flex items-center gap-1.5 text-xs',
                  privacy.status === 'preflight_failed' || privacy.status === 'unconfirmed'
                    ? 'text-danger'
                    : 'text-ink-muted',
                )}
              >
                {privacy.status === 'pending' && (
                  <>
                    <LoaderCircle
                      size={13}
                      aria-hidden="true"
                      className="motion-safe:animate-spin"
                    />
                    <span>{t('privacy.pendingBadge')}</span>
                  </>
                )}
                {privacy.status === 'processed' && (
                  <>
                    <ShieldCheck size={13} aria-hidden="true" />
                    <span>{t('privacy.processed')}</span>
                  </>
                )}
                {privacy.status === 'preflight_failed' && (
                  <>
                    <ShieldAlert size={13} aria-hidden="true" />
                    <span>{t('privacy.preflightFailed')}</span>
                  </>
                )}
                {privacy.status === 'unconfirmed' && (
                  <>
                    <ShieldAlert size={13} aria-hidden="true" />
                    <span>{t('privacy.unconfirmed')}</span>
                  </>
                )}
              </p>
              {revealEligible && (
                <button
                  type="button"
                  aria-pressed={activeOriginals !== null}
                  aria-busy={revealLoading || undefined}
                  disabled={revealLoading}
                  onClick={() => {
                    void toggleReveal();
                  }}
                  className="inline-flex min-h-7 items-center gap-1.5 rounded-lg border border-border bg-surface px-2.5 py-1 text-xs font-medium text-ink transition-colors hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-60"
                >
                  {revealLoading ? (
                    <LoaderCircle
                      size={13}
                      aria-hidden="true"
                      className="motion-safe:animate-spin"
                    />
                  ) : activeOriginals !== null ? (
                    <EyeOff size={13} aria-hidden="true" />
                  ) : (
                    <Eye size={13} aria-hidden="true" />
                  )}
                  <span>
                    {activeOriginals !== null
                      ? t('privacy.hideOriginals')
                      : t('privacy.showOriginals')}
                  </span>
                </button>
              )}
            </div>
            {activeOriginals !== null && (
              <p className="text-xs text-ink-muted">{t('privacy.originalsShown')}</p>
            )}
            {revealError !== null && (
              <p role="alert" className="text-xs text-danger">
                {t(
                  revealError === 'notFound'
                    ? 'privacy.originalsNotFound'
                    : 'privacy.originalsUnavailable',
                )}
              </p>
            )}
          </div>
        )}
      </div>
      {!suppressProtectedContent &&
        turn.cronWakeups
          .filter((wakeup) => wakeup.dispatchMode === 'turn_injected')
          .map((wakeup) => (
            <div
              key={wakeup.occurrenceId}
              role="group"
              aria-label={t('scheduledMessage')}
              className="ml-auto max-w-[88%] rounded-2xl rounded-br-md border border-border bg-surface-muted px-5 py-3"
            >
              <span className="mb-1 block text-xs font-medium text-ink-muted">
                {t('scheduledMessage')}
              </span>
              <p className="text-sm leading-relaxed whitespace-pre-wrap break-words">
                {wakeup.prompt}
              </p>
            </div>
          ))}
      <article aria-label={t('responseFrom', { name: teamName })} className="flex gap-3">
        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-accent">
          <Bot size={18} aria-hidden="true" />
        </div>
        <div className="min-w-0 flex-1 space-y-3">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-sm font-semibold">{teamName}</h2>
            <span
              className={cn('text-xs', turn.status === 'failed' ? 'text-danger' : 'text-ink-muted')}
            >
              {t(`turnStatus.${turn.status}`)}
            </span>
          </div>
          {activityCount > 0 && (
            <div className="rounded-xl border border-border">
              <button
                type="button"
                aria-expanded={activityOpen}
                aria-controls={`activity-${turn.id}`}
                onClick={() => setActivityOpen(!activityOpen)}
                className="flex min-h-11 w-full items-center justify-between gap-3 rounded-xl px-3 text-left text-xs font-medium text-ink-muted hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
              >
                {t('activity', { count: activityCount })}
                <ChevronDown
                  aria-hidden="true"
                  size={15}
                  className={cn('transition-transform', activityOpen && 'rotate-180')}
                />
              </button>
              <ul
                id={`activity-${turn.id}`}
                hidden={!activityOpen}
                className="max-h-52 overflow-y-auto overscroll-contain border-t border-border px-3 py-1 text-xs"
              >
                {members.map((agent) => (
                  <li key={agent.id} className="flex min-h-10 items-center gap-2">
                    <Bot size={14} aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{agent.name}</span>
                    <span className="text-ink-muted">
                      {!active && agent.status === 'running'
                        ? t('activityIncomplete')
                        : t(`agentStatus.${agent.status}`)}
                    </span>
                  </li>
                ))}
                {visibleTools.map((tool) => (
                  <li key={tool.id} className="flex min-h-10 items-center gap-2">
                    <Wrench size={14} aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{tool.name}</span>
                    <span className={tool.status === 'failed' ? 'text-danger' : 'text-ink-muted'}>
                      {!active && (tool.status === 'running' || tool.status === 'waiting')
                        ? t('activityIncomplete')
                        : t(`toolStatus.${tool.status}`)}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {visibleTools.some((tool) => tool.status === 'waiting') && active && (
            <p className="text-xs text-ink-muted">{t('externalTool')}</p>
          )}
          {visibleAssistant !== '' ? (
            canRestoreAssistant ? (
              <div className="min-w-0 text-sm leading-7 whitespace-pre-wrap break-words">
                {restorePlaceholders(visibleAssistant, activeOriginals)}
              </div>
            ) : (
              <ChatResponse
                text={visibleAssistant}
                active={active}
                partial={turn.status !== 'completed'}
              />
            )
          ) : active ? (
            <p className="flex items-center gap-2 text-sm text-ink-muted">
              <LoaderCircle size={16} aria-hidden="true" className="motion-safe:animate-spin" />
              {t('thinking')}
            </p>
          ) : (
            <p className="text-sm text-ink-muted">{t('noResponse')}</p>
          )}
          {turn.status === 'completed' && (
            <span className="flex items-center gap-1 text-xs text-ink-muted">
              <CircleCheck size={13} aria-hidden="true" />
              {t('completed')}
            </span>
          )}
        </div>
      </article>
    </div>
  );
}
