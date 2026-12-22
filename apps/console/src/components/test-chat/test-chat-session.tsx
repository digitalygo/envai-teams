'use client';

import { useTranslations } from 'next-intl';
import { useCallback, useEffect, useState } from 'react';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { useTestChat } from '@/lib/test-chat/use-test-chat';
import { ChatBillingNoticeBanner } from './chat-billing-banner';
import { ChatConversation } from './chat-conversation';
import { ChatOpenPanel } from './chat-open';

export function TestChatSession({
  projectId,
  teamId,
  teamName,
  workspaceId,
  sessionIdentity,
}: {
  projectId: string;
  teamId: string;
  teamName: string;
  workspaceId: string;
  sessionIdentity: string;
}) {
  const t = useTranslations('testChat');
  const chat = useTestChat({ projectId, teamId, workspaceId, sessionIdentity });
  const closeChat = chat.close;
  const [draft, setDraft] = useState('');
  const [anonymize, setAnonymize] = useState(false);
  const [confirmClose, setConfirmClose] = useState(false);
  useDraftGuard({
    dirty: chat.hasCredential || draft !== '',
    message: t('leaveWarning'),
  });
  const close = useCallback(() => {
    closeChat();
    setDraft('');
    setAnonymize(false);
    setConfirmClose(false);
  }, [closeChat]);
  useEffect(() => {
    window.addEventListener('pagehide', close);
    return () => window.removeEventListener('pagehide', close);
  }, [close]);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p role="status" className="text-sm text-ink-muted">
          {t(`phase.${chat.phase}`)}
        </p>
        {(chat.hasCredential || chat.chat !== null || chat.phase === 'connecting') && (
          <Button size="sm" variant="ghost" onClick={() => setConfirmClose(true)}>
            {t('close')}
          </Button>
        )}
      </div>
      {chat.error !== null && (
        <div role="alert" className="rounded-xl border border-danger/30 bg-danger-soft p-4 text-sm">
          <p>{t(`errors.${chat.error.kind}`)}</p>
          {chat.outcomeUnknown && <p className="mt-2">{t('unknownOutcome')}</p>}
        </div>
      )}
      {chat.billingNotices.map((notice) => (
        <ChatBillingNoticeBanner key={notice.id} notice={notice} />
      ))}
      {chat.transcript?.historyIncomplete && (
        <p role="alert" className="rounded-xl border border-border bg-surface-muted p-4 text-sm">
          {t('partialHistory')}
        </p>
      )}
      {chat.canReconnect && (
        <Button
          variant="secondary"
          className="self-start"
          onClick={() => {
            void chat.reconnect();
          }}
        >
          {t('reconnect')}
        </Button>
      )}
      {!chat.hasCredential && chat.chat === null && (
        <ChatOpenPanel
          disabled={chat.phase === 'connecting'}
          connecting={chat.phase === 'connecting'}
          onOpen={() => chat.start()}
        />
      )}
      {chat.chat !== null && (
        <>
          <p className="text-xs text-ink-muted">{t('liveWarning')}</p>
          <ChatConversation
            key={chat.chat.id}
            teamName={teamName}
            transcript={chat.transcript}
            draft={draft}
            onDraftChange={setDraft}
            onSend={chat.send}
            onStop={chat.stop}
            canSend={chat.canSend}
            canStop={chat.canStop}
            active={chat.isActive}
            pendingMessage={chat.pendingMessage}
            pendingProtectedTurn={chat.pendingProtectedTurn}
            canAnonymize={chat.canAnonymize}
            anonymize={anonymize}
            onAnonymizeChange={setAnonymize}
            canReveal={chat.canReveal}
            revealEpoch={chat.revealEpoch}
            onRevealDictionary={chat.fetchTurnDictionary}
          />
        </>
      )}
      <ConfirmDialog
        open={confirmClose}
        title={t('closeTitle')}
        description={t('closeBody')}
        confirmLabel={t('closeConfirm')}
        cancelLabel={t('keepOpen')}
        onConfirm={close}
        onCancel={() => setConfirmClose(false)}
      />
    </div>
  );
}
