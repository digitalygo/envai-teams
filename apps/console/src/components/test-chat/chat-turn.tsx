'use client';

import { Bot, ChevronDown, CircleCheck, LoaderCircle, Wrench } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useState } from 'react';
import { ChatResponse } from './chat-response';
import { cn } from '@/lib/cn';
import type { ChatTurn as Turn } from '@/lib/test-chat/reducer';

export function ChatTurn({ turn, teamName }: { turn: Turn; teamName: string }) {
  const t = useTranslations('testChat');
  const [activityOpen, setActivityOpen] = useState(true);
  const [responseStarted, setResponseStarted] = useState(false);
  if (!responseStarted && turn.assistant !== '') {
    setResponseStarted(true);
    setActivityOpen(false);
  }
  const active = turn.status === 'running' || turn.status === 'stopping';
  const members = turn.agents.filter(
    (agent) => agent.parentId !== null || agent.role !== 'orchestrator',
  );
  const activityCount = members.length + turn.tools.length;

  return (
    <div className="flex flex-col gap-7">
      <div
        role={turn.source === 'cron' ? 'group' : undefined}
        aria-label={turn.source === 'cron' ? t('scheduledMessage') : undefined}
        className="ml-auto max-w-[88%] rounded-2xl rounded-br-md border border-border bg-surface-muted px-5 py-3"
      >
        {turn.source === 'cron' ? (
          <span className="mb-1 block text-xs font-medium text-ink-muted">
            {t('scheduledMessage')}
          </span>
        ) : (
          <span className="sr-only">{t('you')}</span>
        )}
        <p className="text-sm leading-relaxed whitespace-pre-wrap break-words">
          {turn.input || t('inputUnavailable')}
        </p>
      </div>
      {turn.cronWakeups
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
                {turn.tools.map((tool) => (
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
          {turn.tools.some((tool) => tool.status === 'waiting') && active && (
            <p className="text-xs text-ink-muted">{t('externalTool')}</p>
          )}
          {turn.assistant !== '' ? (
            <ChatResponse
              text={turn.assistant}
              active={active}
              partial={turn.status !== 'completed'}
            />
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
