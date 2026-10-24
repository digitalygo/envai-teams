'use client';

import { useTranslations } from 'next-intl';
import { useCallback, useEffect, useState } from 'react';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { useTestChat } from '@/lib/test-chat/use-test-chat';
import { ChatCredential } from './chat-credential';
import { ChatConversation } from './chat-conversation';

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
  const [credentialDirty, setCredentialDirty] = useState(false);
  const [confirmClose, setConfirmClose] = useState(false);
  const [credentialVersion, setCredentialVersion] = useState(0);
  useDraftGuard({
    dirty: credentialDirty || chat.hasCredential || draft !== '',
    message: t('leaveWarning'),
  });
  const close = useCallback(() => {
    closeChat();
    setDraft('');
    setCredentialDirty(false);
    setCredentialVersion((current) => current + 1);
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
        {(chat.hasCredential || chat.chat !== null || credentialDirty) && (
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
        <div className="rounded-2xl border border-border bg-surface p-5 sm:p-7">
          <h2 className="mb-2 text-base font-semibold">{t('credential.title')}</h2>
          <p className="mb-5 max-w-2xl text-sm leading-relaxed text-ink-muted">
            {t('credential.description')}
          </p>
          <ChatCredential
            key={credentialVersion}
            disabled={chat.phase === 'connecting'}
            connecting={chat.phase === 'connecting'}
            onConnect={chat.start}
            onDirtyChange={setCredentialDirty}
          />
        </div>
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
