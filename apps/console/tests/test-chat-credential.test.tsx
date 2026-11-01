import { StrictMode, type ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { ChatTransportError } from '@/lib/test-chat/errors';
import {
  useTestChat,
  type TestChatTransport,
  type UseTestChatOptions,
} from '@/lib/test-chat/use-test-chat';
import {
  deferred,
  fakeChatTransport,
  fakeCredentialProvider,
  testChatScope,
  testChatWireChat,
  turnStarted,
  turnTerminal,
} from './test-chat-fixtures';

function renderAutoChat(
  options: {
    provider?: ReturnType<typeof fakeCredentialProvider>;
    transport?: ReturnType<typeof fakeChatTransport>;
    props?: Partial<UseTestChatOptions>;
  } = {},
) {
  const fake = options.transport ?? fakeChatTransport();
  const credentials = options.provider ?? fakeCredentialProvider();
  const hook = renderHook((props: UseTestChatOptions) => useTestChat(props), {
    initialProps: {
      ...testChatScope,
      transport: fake.transport,
      credentials: credentials.provider,
      ...options.props,
    },
  });
  const open = async () => {
    let accepted = false;
    await act(async () => {
      accepted = await hook.result.current.start();
    });
    return accepted;
  };
  const send = async (message = 'Hello team') => {
    let accepted = false;
    await act(async () => {
      accepted = await hook.result.current.send(message);
    });
    return accepted;
  };
  return { ...hook, ...fake, credentials, open, send };
}

function openPending(view: { result: { current: ReturnType<typeof useTestChat> } }) {
  let opening!: Promise<boolean>;
  act(() => {
    opening = view.result.current.start();
  });
  return opening;
}

async function settleIssuance(opening: Promise<boolean>, settle: () => void) {
  await act(async () => {
    settle();
    expect(await opening).toBe(false);
  });
}

afterEach(() => vi.restoreAllMocks());

describe('automatic credential issuance', () => {
  it('issues no credential and starts no session before an explicit activation', async () => {
    const view = renderAutoChat();
    expect(view.credentials.issueCalls).toHaveLength(0);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    expect(view.transport.create).not.toHaveBeenCalled();
    expect(view.transport.stream).not.toHaveBeenCalled();
    expect(view.transport.send).not.toHaveBeenCalled();
    view.unmount();
    await act(async () => {});
    expect(view.credentials.issueCalls).toHaveLength(0);
    expect(view.credentials.revokeCalls).toHaveLength(0);
  });

  it('mints one identifiable temporary credential per explicit open and keeps the token private', async () => {
    const view = renderAutoChat();
    expect(await view.open()).toBe(true);
    expect(view.credentials.issueCalls).toHaveLength(1);
    expect(view.credentials.issueCalls[0]?.projectId).toBe(testChatScope.projectId);
    const token = view.credentials.issued[0]!.token;
    expect(view.transport.capabilities).toHaveBeenCalledWith(
      expect.objectContaining({ apiKey: token, projectId: testChatScope.projectId }),
    );
    expect(view.transport.create).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: testChatScope.projectId,
        workspaceId: testChatScope.workspaceId,
        teamId: testChatScope.teamId,
      }),
    );
    expect(view.transport.stream).toHaveBeenCalledWith(
      expect.objectContaining({
        apiKey: token,
        projectId: testChatScope.projectId,
        after: 0,
      }),
    );
    expect(view.transport.send).not.toHaveBeenCalled();
    expect(view.transport.cancel).not.toHaveBeenCalled();
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      hasCredential: true,
      canSend: true,
    });
    expect(view.result.current.transcript?.turns).toHaveLength(0);
    expect(view.result.current.pendingMessage).toBeNull();
    const exposed = JSON.stringify(view.result.current);
    expect(exposed).not.toContain(token);
    expect(exposed).not.toContain('key_fake_');
    expect(Object.keys(view.result.current)).not.toContain('token');
  });

  it('waits for an explicit send before any paid request', async () => {
    const view = renderAutoChat();
    await view.open();
    expect(view.transport.send).not.toHaveBeenCalled();
    expect(view.result.current.pendingMessage).toBeNull();
    expect(view.result.current.transcript?.turns).toHaveLength(0);
    expect(await view.send('Hello team')).toBe(true);
    expect(view.transport.send).toHaveBeenCalledTimes(1);
    expect(view.transport.send).toHaveBeenCalledWith(
      expect.objectContaining({ apiKey: view.credentials.issued[0]!.token, message: 'Hello team' }),
    );
  });

  it('blocks a concurrent second activation while one issuance is in flight', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    expect(await view.result.current.start()).toBe(false);
    expect(view.credentials.issueCalls).toHaveLength(1);
    await act(async () => {
      view.credentials.issued[0]!.resolve();
      expect(await opening).toBe(true);
    });
    expect(view.credentials.issueCalls).toHaveLength(1);
    expect(view.transport.create).toHaveBeenCalledTimes(1);
  });

  it('never issues from mount effects and mints exactly one credential under strict mode', async () => {
    const provider = fakeCredentialProvider();
    const fake = fakeChatTransport();
    const wrapper = ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode>;
    const { result, unmount } = renderHook(
      () =>
        useTestChat({
          ...testChatScope,
          transport: fake.transport,
          credentials: provider.provider,
        }),
      { wrapper },
    );
    await act(async () => {});
    expect(provider.issueCalls).toHaveLength(0);
    await act(async () => expect(await result.current.start()).toBe(true));
    expect(provider.issueCalls).toHaveLength(1);
    expect(provider.issued).toHaveLength(1);
    expect(fake.transport.create).toHaveBeenCalledTimes(1);
    unmount();
    await act(async () => {});
    expect(provider.revokeCalls).toHaveLength(1);
  });

  it('sanitizes issuance failures and retries only on an explicit new activation', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    const leaked = provider.issued[0]!.token;
    await settleIssuance(opening, () => {
      provider.issued[0]!.reject(new Error(`${leaked} leaked`));
    });
    expect(view.result.current).toMatchObject({
      phase: 'error',
      hasCredential: false,
      error: { kind: 'network', outcomeUnknown: false },
    });
    expect(JSON.stringify(view.result.current)).not.toContain(leaked);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    await act(async () => {});
    expect(view.credentials.issueCalls).toHaveLength(1);
    const retry = openPending(view);
    expect(view.credentials.issueCalls).toHaveLength(2);
    await act(async () => {
      provider.issued[1]!.resolve();
      expect(await retry).toBe(true);
    });
    expect(view.credentials.issueCalls).toHaveLength(2);
  });

  it('rejects a credential issued for another project and revokes it in the original scope', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    await settleIssuance(opening, () => {
      provider.issued[0]!.resolve({ projectId: 'prj_other' });
    });
    expect(view.result.current).toMatchObject({
      phase: 'error',
      hasCredential: false,
      error: { kind: 'server', outcomeUnknown: false },
    });
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    expect(view.transport.create).not.toHaveBeenCalled();
  });

  it('revokes a credential whose token never reaches the controller', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    await settleIssuance(opening, () => {
      provider.issued[0]!.resolve({}, false);
    });
    expect(view.result.current).toMatchObject({ phase: 'error', hasCredential: false });
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
  });
});

describe('owned credential lifecycle', () => {
  it('revokes the exact late-issued key when its creation lands after close', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    act(() => view.result.current.close());
    await settleIssuance(opening, () => {
      provider.issued[0]!.resolve();
    });
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    expect(view.transport.create).not.toHaveBeenCalled();
    expect(view.result.current).toMatchObject({ phase: 'idle', hasCredential: false, error: null });
  });

  it('revokes the exact late-issued key when its creation lands after dispose', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    view.unmount();
    await settleIssuance(opening, () => {
      provider.issued[0]!.resolve();
    });
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.transport.create).not.toHaveBeenCalled();
  });

  it('revokes a late-issued key with the original project scope after a scope change', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    view.rerender({
      ...testChatScope,
      projectId: 'prj_new',
      transport: view.transport,
      credentials: provider.provider,
    });
    await settleIssuance(opening, () => {
      provider.issued[0]!.resolve();
    });
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.credentials.issueCalls.map((call) => call.projectId)).toEqual([
      testChatScope.projectId,
    ]);
    expect(view.transport.create).not.toHaveBeenCalled();
  });

  it('ignores a late issuance rejection after close without touching the idle snapshot', async () => {
    const provider = fakeCredentialProvider({ manual: true });
    const view = renderAutoChat({ provider });
    const opening = openPending(view);
    act(() => view.result.current.close());
    await settleIssuance(opening, () => {
      provider.issued[0]!.reject(new Error(provider.issued[0]!.token));
    });
    expect(view.result.current).toMatchObject({ phase: 'idle', hasCredential: false, error: null });
    expect(JSON.stringify(view.result.current)).not.toContain(provider.issued[0]!.token);
    expect(view.credentials.revokeCalls).toHaveLength(0);
  });

  it('revokes the owned key exactly once when initialization fails', async () => {
    const provider = fakeCredentialProvider();
    const fake = fakeChatTransport();
    fake.transport.create.mockRejectedValue(new ApiError('network'));
    const view = renderAutoChat({ provider, transport: fake });
    expect(await view.open()).toBe(false);
    expect(view.result.current).toMatchObject({
      phase: 'error',
      hasCredential: false,
      error: { kind: 'network', outcomeUnknown: true },
    });
    expect(view.transport.stream).not.toHaveBeenCalled();
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    await act(async () => {});
    expect(view.credentials.issueCalls).toHaveLength(1);
    act(() => view.result.current.close());
    view.unmount();
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(1);
  });

  it('revokes the owned key on idle close and never touches manual credentials', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    const owned = provider.issued[0]!;
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: owned.keyId },
    ]);
    expect(view.result.current.hasCredential).toBe(false);
    await act(async () => {
      expect(await view.result.current.start('manual-existing-key')).toBe(true);
    });
    expect(view.result.current.hasCredential).toBe(true);
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(1);
  });

  it('never revokes or cancels server work when closing during an active turn', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    const token = provider.issued[0]!.token;
    await view.send();
    view.emit(turnStarted());
    expect(view.result.current.isActive).toBe(true);
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(0);
    expect(view.transport.cancel).not.toHaveBeenCalled();
    expect(view.result.current).toMatchObject({
      phase: 'idle',
      hasCredential: false,
      chat: null,
      transcript: null,
    });
    expect(JSON.stringify(view.result.current)).not.toContain(token);
  });

  it('never revokes when closing with an unknown submission outcome', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    view.transport.send.mockRejectedValueOnce(new ChatTransportError('network', null, true));
    expect(await view.send()).toBe(false);
    expect(view.result.current.outcomeUnknown).toBe(true);
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(0);
    expect(view.transport.cancel).not.toHaveBeenCalled();
  });

  it('never revokes when closing while the send request is still pending', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    act(() => view.result.current.close());
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: 'cmpl_00000000000000000000000001' });
      expect(await pending).toBe(false);
    });
    expect(view.credentials.revokeCalls).toHaveLength(0);
    expect(view.transport.cancel).not.toHaveBeenCalled();
  });

  it('never revokes while a cancellation is pending', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    await view.send();
    view.emit(turnStarted());
    const cancellation = deferred<Awaited<ReturnType<TestChatTransport['cancel']>>>();
    view.transport.cancel.mockReturnValue(cancellation.promise);
    let stopping!: Promise<boolean>;
    act(() => {
      stopping = view.result.current.stop();
    });
    act(() => view.result.current.close());
    await act(async () => {
      cancellation.resolve({ turn_id: 'cmpl_00000000000000000000000001' });
      expect(await stopping).toBe(false);
    });
    expect(view.transport.cancel).toHaveBeenCalledTimes(1);
    expect(view.credentials.revokeCalls).toHaveLength(0);
  });

  it('clears the raw credential on an auth failure and revokes only when idle', async () => {
    const idle = renderAutoChat();
    await idle.open();
    const idleToken = idle.credentials.issued[0]!.token;
    await act(async () => {
      idle.streams[0]!.completion.reject(new ChatTransportError('unauthenticated', 401));
    });
    expect(idle.result.current).toMatchObject({ hasCredential: false, phase: 'disconnected' });
    expect(JSON.stringify(idle.result.current)).not.toContain(idleToken);
    await act(async () => {});
    expect(idle.credentials.revokeCalls).toHaveLength(1);

    const active = renderAutoChat();
    await active.open();
    await active.send();
    active.emit(turnStarted());
    await act(async () => {
      active.streams[0]!.completion.reject(new ChatTransportError('unauthenticated', 401));
    });
    expect(active.result.current.hasCredential).toBe(false);
    await act(async () => {});
    expect(active.credentials.revokeCalls).toHaveLength(0);
  });

  it('bounds a failed revocation to the one-hour expiry without retries or retained secrets', async () => {
    const provider = fakeCredentialProvider({ revokeFails: true });
    const view = renderAutoChat({ provider });
    await view.open();
    const token = provider.issued[0]!.token;
    act(() => view.result.current.close());
    await act(async () => {});
    act(() => view.result.current.close());
    view.unmount();
    await act(async () => {});
    expect(provider.revokeCalls).toHaveLength(1);
    expect(JSON.stringify(view.result.current)).not.toContain(token);
  });

  it('deduplicates double close and duplicate pagehide listeners into one revocation', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    act(() => {
      view.result.current.close();
      view.result.current.close();
      window.dispatchEvent(new Event('pagehide'));
      window.dispatchEvent(new Event('pagehide'));
    });
    await act(async () => {});
    expect(provider.revokeCalls).toHaveLength(1);
    expect(view.transport.cancel).not.toHaveBeenCalled();
  });

  it('settles a late chat creation after close and keeps revocation bounded', async () => {
    const provider = fakeCredentialProvider();
    const fake = fakeChatTransport();
    const creation = deferred<typeof testChatWireChat>();
    fake.transport.create.mockReturnValueOnce(creation.promise);
    const view = renderAutoChat({ provider, transport: fake });
    const opening = openPending(view);
    await waitFor(() => expect(fake.transport.create).toHaveBeenCalledTimes(1));
    act(() => view.result.current.close());
    await act(async () => {
      creation.resolve(testChatWireChat);
      expect(await opening).toBe(false);
    });
    expect(view.transport.stream).not.toHaveBeenCalled();
    await act(async () => {});
    expect(provider.revokeCalls).toHaveLength(1);
  });

  it('retains partial output and terminal reconciliation without reissuing a credential', async () => {
    const view = renderAutoChat();
    await view.open();
    await view.send();
    view.emit(turnStarted());
    view.emit(turnTerminal(2));
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false, canSend: true });
    expect(view.credentials.issueCalls).toHaveLength(1);
    expect(view.result.current.transcript?.turns[0]?.status).toBe('completed');
  });
});

describe('credential scope and manual seam', () => {
  it('never reuses an issued credential across project scopes', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    const firstToken = provider.issued[0]!.token;
    view.rerender({
      ...testChatScope,
      projectId: 'prj_new',
      transport: view.transport,
      credentials: provider.provider,
    });
    await act(async () => {});
    expect(provider.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
    expect(view.result.current).toMatchObject({ phase: 'idle', hasCredential: false });
    expect(await view.open()).toBe(true);
    expect(provider.issueCalls.map((call) => call.projectId)).toEqual([
      testChatScope.projectId,
      'prj_new',
    ]);
    const secondToken = provider.issued[1]!.token;
    expect(secondToken).not.toBe(firstToken);
    expect(view.transport.capabilities).toHaveBeenLastCalledWith(
      expect.objectContaining({ apiKey: secondToken }),
    );
    expect(view.transport.stream).toHaveBeenLastCalledWith(
      expect.objectContaining({ apiKey: secondToken }),
    );
  });

  it.each(['teamId', 'workspaceId', 'sessionIdentity'] as const)(
    'ends the owned credential when %s changes instead of reusing it',
    async (field) => {
      const provider = fakeCredentialProvider();
      const view = renderAutoChat({ provider });
      await view.open();
      const owned = provider.issued[0]!;
      view.rerender({
        ...testChatScope,
        [field]: `${testChatScope[field]}_other`,
        transport: view.transport,
        credentials: provider.provider,
      });
      await act(async () => {});
      expect(provider.revokeCalls).toEqual([
        { projectId: testChatScope.projectId, keyId: owned.keyId },
      ]);
      expect(view.result.current).toMatchObject({ phase: 'idle', hasCredential: false });
    },
  );

  it('keeps one session across re-renders in the same scope', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({ provider });
    await view.open();
    view.rerender({
      ...testChatScope,
      transport: view.transport,
      credentials: provider.provider,
    });
    expect(view.result.current).toMatchObject({ phase: 'ready', hasCredential: true });
    expect(provider.issueCalls).toHaveLength(1);
    expect(provider.revokeCalls).toHaveLength(0);
    expect(view.transport.create).toHaveBeenCalledTimes(1);
  });

  it('keeps the manual start seam free of minting and revocation', async () => {
    const view = renderAutoChat();
    await act(async () => expect(await view.result.current.start('  ')).toBe(false));
    await act(async () =>
      expect(await view.result.current.start('manual-existing-key')).toBe(true),
    );
    expect(view.credentials.issueCalls).toHaveLength(0);
    expect(view.transport.capabilities).toHaveBeenCalledWith(
      expect.objectContaining({ apiKey: 'manual-existing-key' }),
    );
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(0);
    expect(view.result.current.hasCredential).toBe(false);
  });
});

describe('required scope guard rejects null and empty fields', () => {
  const scopeFields = ['projectId', 'teamId', 'workspaceId', 'sessionIdentity'] as const;
  const invalidScopes = scopeFields.flatMap((field) =>
    [null, ''].map((value) => ({ field, value })),
  );

  it.each(invalidScopes)(
    'refuses automatic and manual start when $field is $value',
    async ({ field, value }) => {
      const provider = fakeCredentialProvider();
      const view = renderAutoChat({
        provider,
        props: { ...testChatScope, [field]: value },
      });
      await act(async () => {
        expect(await view.result.current.start()).toBe(false);
      });
      await act(async () => {
        expect(await view.result.current.start('manual-existing-key')).toBe(false);
      });
      expect(provider.issueCalls).toHaveLength(0);
      expect(provider.revokeCalls).toHaveLength(0);
      expect(view.transport.capabilities).not.toHaveBeenCalled();
      expect(view.transport.create).not.toHaveBeenCalled();
      expect(view.transport.send).not.toHaveBeenCalled();
      expect(view.transport.stream).not.toHaveBeenCalled();
    },
  );

  it('never mints a credential when sessionIdentity is an empty string', async () => {
    const provider = fakeCredentialProvider();
    const view = renderAutoChat({
      provider,
      props: { ...testChatScope, sessionIdentity: '' },
    });
    expect(await view.open()).toBe(false);
    expect(provider.issueCalls).toHaveLength(0);
    expect(provider.issued).toHaveLength(0);
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    expect(view.transport.create).not.toHaveBeenCalled();
  });
});

describe('billing refusal keeps the credential', () => {
  const billingNotice = {
    id: 'evt_00000000000000000000000090',
    type: 'billing.credit_exhausted',
    reason: 'credit_exhausted',
    scope: 'company',
    currency: 'EUR',
    resetAt: null,
    amount: null,
    remaining: null,
    turnId: null,
  } as const;

  it('never revokes the good temporary key when the 402 refusal is only about credit', async () => {
    const provider = fakeCredentialProvider();
    const fake = fakeChatTransport();
    fake.transport.send.mockRejectedValue(
      new ChatTransportError('billing', 402, false, billingNotice),
    );
    const view = renderAutoChat({ provider, transport: fake });
    await view.open();
    expect(await view.send()).toBe(false);
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      canSend: true,
      outcomeUnknown: false,
      error: { kind: 'billing', outcomeUnknown: false },
      billingNotices: [billingNotice],
    });
    await act(async () => {});
    expect(view.credentials.revokeCalls).toHaveLength(0);
    act(() => view.result.current.close());
    await act(async () => {});
    expect(view.credentials.revokeCalls).toEqual([
      { projectId: testChatScope.projectId, keyId: provider.issued[0]!.keyId },
    ]);
  });

  it('issues a fresh temporary key for the next chat and can send again once funds return', async () => {
    const provider = fakeCredentialProvider();
    const fake = fakeChatTransport();
    fake.transport.send.mockRejectedValueOnce(
      new ChatTransportError('billing', 402, false, billingNotice),
    );
    const view = renderAutoChat({ provider, transport: fake });
    await view.open();
    expect(await view.send()).toBe(false);
    act(() => view.result.current.close());
    await act(async () => {});
    await view.open();
    expect(provider.issueCalls).toHaveLength(2);
    expect(view.result.current.billingNotices).toEqual([]);
    expect(await view.send()).toBe(true);
    expect(view.result.current.pendingMessage).toBeNull();
  });
});
