import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ChatConversation,
  type ChatConversationProps,
} from '@/components/test-chat/chat-conversation';
import { ChatCredential } from '@/components/test-chat/chat-credential';
import { ChatResponse, safeChatLink } from '@/components/test-chat/chat-response';
import { ChatTurn } from '@/components/test-chat/chat-turn';
import { messages } from '@/i18n/messages';
import { createChatState, type ChatTurn as Turn } from '@/lib/test-chat/reducer';
import { renderWithProviders } from './helpers';

const copy = messages.testChat;

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((settle) => {
    resolve = settle;
  });
  return { promise, resolve };
}

function makeTurn(overrides: Partial<Turn> = {}): Turn {
  return {
    id: 'turn-presentation',
    input: 'Controlla la proposta',
    source: 'user',
    cronWakeups: [],
    status: 'running',
    assistant: '',
    agents: [],
    tools: [],
    usage: null,
    cost: null,
    failureCode: null,
    ...overrides,
  };
}

function conversationProps(overrides: Partial<ChatConversationProps> = {}): ChatConversationProps {
  return {
    teamName: 'Ricerca',
    transcript: createChatState('chat-presentation'),
    draft: '',
    onDraftChange: vi.fn(),
    onSend: vi.fn().mockResolvedValue(true),
    onStop: vi.fn().mockResolvedValue(true),
    canSend: true,
    canStop: false,
    active: false,
    pendingMessage: null,
    ...overrides,
  };
}

function Composer({
  initialDraft = '',
  ...props
}: Partial<ChatConversationProps> & { initialDraft?: string }) {
  const [draft, setDraft] = useState(initialDraft);
  return <ChatConversation {...conversationProps(props)} draft={draft} onDraftChange={setDraft} />;
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('ChatCredential in-memory credential entry', () => {
  it('erases an unsubmitted key on pagehide and removes the lifecycle listener on unmount', () => {
    const onDirtyChange = vi.fn();
    const { unmount } = renderWithProviders(
      <ChatCredential
        disabled={false}
        connecting={false}
        onConnect={vi.fn()}
        onDirtyChange={onDirtyChange}
      />,
    );
    fireEvent.change(screen.getByLabelText(copy.credential.label), {
      target: { value: 'test-only-unsent-key' },
    });
    fireEvent(window, new Event('pagehide'));
    expect(screen.getByLabelText(copy.credential.label)).toHaveValue('');
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);
    unmount();
    onDirtyChange.mockClear();
    fireEvent(window, new Event('pagehide'));
    expect(onDirtyChange).not.toHaveBeenCalled();
  });

  it('clears the secret before connecting, trims it, and never writes browser storage', async () => {
    const connection = deferred<boolean>();
    const onDirtyChange = vi.fn();
    const write = vi.spyOn(Storage.prototype, 'setItem');
    const read = vi.spyOn(Storage.prototype, 'getItem');
    const onConnect = vi.fn((key: string) => {
      expect(screen.getByLabelText(copy.credential.label)).toHaveValue('');
      expect(key).toBe('test-only-credential');
      return connection.promise;
    });
    const { container } = renderWithProviders(
      <ChatCredential
        disabled={false}
        connecting={false}
        onConnect={onConnect}
        onDirtyChange={onDirtyChange}
      />,
    );
    const input = screen.getByLabelText(copy.credential.label);
    expect(input).toHaveAttribute('type', 'password');
    expect(input).toHaveAttribute('autocomplete', 'off');
    fireEvent.change(input, { target: { value: '  test-only-credential  ' } });
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);
    fireEvent.submit(container.querySelector('form')!);
    expect(onConnect).toHaveBeenCalledTimes(1);
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);
    fireEvent.change(input, { target: { value: 'second-test-credential' } });
    fireEvent.submit(container.querySelector('form')!);
    expect(onConnect).toHaveBeenCalledTimes(1);
    expect(write).not.toHaveBeenCalled();
    expect(read).not.toHaveBeenCalled();
    expect(document.cookie).not.toContain('credential');
    await act(async () => connection.resolve(false));
    onConnect.mockImplementation(() => Promise.resolve(true));
    fireEvent.submit(container.querySelector('form')!);
    await act(async () => {});
    expect(onConnect).toHaveBeenLastCalledWith('second-test-credential');
    expect(input).toHaveValue('');
    expect(write).not.toHaveBeenCalled();
  });

  it('ignores empty and disabled submits and exposes the connecting state', () => {
    const onConnect = vi.fn().mockResolvedValue(true);
    const props = { disabled: false, connecting: false, onConnect, onDirtyChange: vi.fn() };
    const { container, rerender } = renderWithProviders(<ChatCredential {...props} />);
    const input = screen.getByLabelText(copy.credential.label);
    fireEvent.change(input, { target: { value: '   ' } });
    fireEvent.submit(container.querySelector('form')!);
    expect(onConnect).not.toHaveBeenCalled();
    rerender(<ChatCredential {...props} disabled connecting />);
    expect(input).toBeDisabled();
    expect(screen.getByRole('button', { name: copy.connecting })).toBeDisabled();
    fireEvent.submit(container.querySelector('form')!);
    expect(onConnect).not.toHaveBeenCalled();
  });
});

describe('ChatConversation composer and transcript', () => {
  it('requires a nonblank draft and an available connection', () => {
    const props = conversationProps();
    const { rerender } = renderWithProviders(<ChatConversation {...props} />);
    expect(screen.getByRole('button', { name: copy.send })).toBeDisabled();
    expect(screen.getByText(copy.emptyBody)).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: copy.message })).toHaveAttribute(
      'maxlength',
      '100000',
    );
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    expect(props.onSend).not.toHaveBeenCalled();
    rerender(<ChatConversation {...props} draft="Question" canSend={false} />);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    expect(props.onSend).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: copy.send })).toBeDisabled();
  });

  it('submits once on plain Enter, preserves rejected text, and clears only accepted text', async () => {
    const accepted = deferred<boolean>();
    const onSend = vi.fn().mockReturnValueOnce(accepted.promise).mockResolvedValueOnce(true);
    renderWithProviders(<Composer initialDraft="Question" onSend={onSend} />);
    const input = screen.getByRole('textbox');
    fireEvent.keyDown(input, { key: 'Enter' });
    fireEvent.keyDown(input, { key: 'Enter' });
    fireEvent.click(screen.getByRole('button', { name: copy.send }));
    expect(onSend).toHaveBeenCalledTimes(1);
    expect(onSend).toHaveBeenCalledWith('Question');
    expect(input).toHaveValue('Question');
    await act(async () => accepted.resolve(false));
    expect(input).toHaveValue('Question');
    await userEvent.click(screen.getByRole('button', { name: copy.send }));
    expect(onSend).toHaveBeenCalledTimes(2);
    expect(input).toHaveValue('');
    expect(input).toHaveFocus();
  });

  it('keeps edits made while a previous send is pending', async () => {
    const accepted = deferred<boolean>();
    const onSend = vi.fn().mockReturnValue(accepted.promise);
    renderWithProviders(<Composer initialDraft="First question" onSend={onSend} />);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Follow-up question' } });
    await act(async () => accepted.resolve(true));
    expect(screen.getByRole('textbox')).toHaveValue('Follow-up question');
    expect(onSend).toHaveBeenCalledWith('First question');
  });

  it.each([
    ['Shift+Enter', { key: 'Enter', shiftKey: true }],
    ['IME composition', { key: 'Enter', isComposing: true }],
    ['IME key code', { key: 'Enter', keyCode: 229 }],
    ['key repeat', { key: 'Enter', repeat: true }],
    ['ordinary typing', { key: 'a' }],
  ])('does not send or prevent %s', (_name, key) => {
    const props = conversationProps({ draft: 'Question' });
    renderWithProviders(<ChatConversation {...props} />);
    expect(fireEvent.keyDown(screen.getByRole('textbox'), key)).toBe(true);
    expect(props.onSend).not.toHaveBeenCalled();
  });

  it('does not update a removed composer when its send finishes', async () => {
    const accepted = deferred<boolean>();
    const props = conversationProps({
      draft: 'Question',
      onSend: vi.fn().mockReturnValue(accepted.promise),
    });
    const { unmount } = renderWithProviders(<ChatConversation {...props} />);
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    unmount();
    await act(async () => accepted.resolve(true));
    expect(props.onDraftChange).not.toHaveBeenCalled();
  });

  it('replaces send with stop for an active turn without submitting another message', async () => {
    const props = conversationProps({ draft: 'Question' });
    const { rerender } = renderWithProviders(<ChatConversation {...props} />);
    expect(screen.getByRole('button', { name: copy.send })).toBeEnabled();
    rerender(
      <ChatConversation
        {...props}
        active
        canSend={false}
        canStop
        pendingMessage="Accepted question"
      />,
    );
    expect(screen.queryByRole('button', { name: copy.send })).not.toBeInTheDocument();
    expect(screen.queryByText(copy.emptyBody)).not.toBeInTheDocument();
    expect(screen.getByText('Accepted question')).toBeInTheDocument();
    expect(screen.getByText(copy.sending)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: copy.stop }));
    expect(props.onStop).toHaveBeenCalledTimes(1);
    expect(props.onSend).not.toHaveBeenCalled();
    rerender(<ChatConversation {...props} active canSend={false} canStop={false} />);
    expect(screen.getByRole('button', { name: copy.stop })).toBeDisabled();
  });

  it('renders historical turns and pauses following until the reader returns to latest', () => {
    let resize = () => {};
    const disconnect = vi.fn();
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(callback: () => void) {
          resize = callback;
        }
        observe = vi.fn();
        disconnect = disconnect;
      },
    );
    const transcript = {
      ...createChatState('chat-presentation'),
      turns: [makeTurn({ status: 'completed', assistant: 'A completed answer.' })],
    };
    const props = conversationProps({ transcript });
    const { rerender, unmount } = renderWithProviders(<ChatConversation {...props} />);
    const viewport = screen.getByRole('region', { name: copy.conversation });
    let height = 1200;
    Object.defineProperties(viewport, {
      scrollHeight: { configurable: true, get: () => height },
      clientHeight: { configurable: true, value: 200 },
    });
    act(() => resize());
    expect(viewport.scrollTop).toBe(1200);
    viewport.scrollTop = 200;
    fireEvent.scroll(viewport);
    expect(screen.getByRole('button', { name: copy.latest })).toBeInTheDocument();
    height = 1600;
    rerender(<ChatConversation {...props} pendingMessage="New incoming turn" />);
    act(() => resize());
    expect(viewport.scrollTop).toBe(200);
    fireEvent.click(screen.getByRole('button', { name: copy.latest }));
    expect(viewport.scrollTop).toBe(1600);
    expect(screen.queryByRole('button', { name: copy.latest })).not.toBeInTheDocument();
    viewport.scrollTop = 1410;
    fireEvent.scroll(viewport);
    expect(screen.queryByRole('button', { name: copy.latest })).not.toBeInTheDocument();
    expect(screen.getByText('A completed answer.')).toBeInTheDocument();
    unmount();
    expect(disconnect).toHaveBeenCalled();
  });
});

describe('ChatTurn activity disclosure', () => {
  const activity = {
    agents: [
      {
        id: 'root',
        name: 'Private root activity',
        role: 'orchestrator',
        parentId: null,
        model: null,
        text: '',
        status: 'running' as const,
        outcome: null,
      },
      {
        id: 'member',
        name: 'Research member',
        role: 'researcher',
        parentId: 'root',
        model: null,
        text: '',
        status: 'done' as const,
        outcome: null,
      },
    ],
    tools: [
      {
        id: 'tool',
        agentId: 'member',
        name: 'Lookup sources',
        kind: 'server',
        status: 'completed' as const,
      },
    ],
  };

  it('starts expanded, collapses once on the first answer, and respects manual reopening', async () => {
    const turn = makeTurn(activity);
    const { rerender } = renderWithProviders(<ChatTurn turn={turn} teamName="Research team" />);
    const toggle = screen.getByRole('button', { expanded: true });
    expect(screen.getByText('Research member')).toBeVisible();
    expect(screen.queryByText('Private root activity')).not.toBeInTheDocument();
    expect(screen.getByText(copy.thinking)).toBeInTheDocument();
    rerender(<ChatTurn turn={{ ...turn, assistant: 'First words' }} teamName="Research team" />);
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByText('Research member')).not.toBeVisible();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    rerender(
      <ChatTurn
        turn={{ ...turn, assistant: 'First words and further tokens' }}
        teamName="Research team"
      />,
    );
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText('Research member')).toBeVisible();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
  });

  it('renders an automatically started cron prompt as scheduled, not as human input', () => {
    renderWithProviders(
      <ChatTurn
        turn={makeTurn({ input: 'Esegui il controllo', source: 'cron' })}
        teamName="Research team"
      />,
    );
    const scheduledMessage = screen.getByRole('group', { name: copy.scheduledMessage });
    expect(within(scheduledMessage).getByText('Esegui il controllo')).toBeInTheDocument();
    expect(within(scheduledMessage).getByText(copy.scheduledMessage)).toBeInTheDocument();
    expect(screen.queryByText(copy.you)).not.toBeInTheDocument();
  });

  it('renders injected cron prompts separately without changing the original human message', () => {
    renderWithProviders(
      <ChatTurn
        turn={makeTurn({
          input: 'Richiesta iniziale',
          cronWakeups: [
            {
              occurrenceId: 'occ_00000000000000000000000001',
              prompt: 'Controlla gli aggiornamenti',
              dispatchMode: 'turn_injected',
            },
          ],
        })}
        teamName="Research team"
      />,
    );
    expect(screen.getByText('Richiesta iniziale')).toBeInTheDocument();
    expect(screen.getByText(copy.you)).toBeInTheDocument();
    const scheduledMessage = screen.getByRole('group', { name: copy.scheduledMessage });
    expect(within(scheduledMessage).getByText('Controlla gli aggiornamenti')).toBeInTheDocument();
  });

  it('shows external-tool waiting, failures, unavailable input, and terminal response states', () => {
    const turn = makeTurn({
      ...activity,
      input: '',
      agents: activity.agents.map((agent) => ({ ...agent, status: 'running' })),
      tools: [
        {
          id: 'waiting',
          agentId: 'member',
          name: 'Browser approval',
          kind: 'client',
          status: 'waiting',
        },
        {
          id: 'failed',
          agentId: 'member',
          name: 'Unavailable lookup',
          kind: 'server',
          status: 'failed',
        },
      ],
    });
    const { rerender } = renderWithProviders(<ChatTurn turn={turn} teamName="Research team" />);
    expect(screen.getByText(copy.inputUnavailable)).toBeInTheDocument();
    expect(screen.getByText(copy.externalTool)).toBeInTheDocument();
    expect(screen.getByText(copy.toolStatus.failed)).toBeInTheDocument();
    rerender(<ChatTurn turn={{ ...turn, status: 'failed' }} teamName="Research team" />);
    expect(screen.getByText(copy.noResponse)).toBeInTheDocument();
    expect(screen.getAllByText(copy.turnStatus.failed)).toHaveLength(2);
    expect(screen.queryByText(copy.externalTool)).not.toBeInTheDocument();
    expect(screen.getAllByText(copy.activityIncomplete)).toHaveLength(2);
    expect(screen.queryByText(copy.agentStatus.running)).not.toBeInTheDocument();
    expect(screen.queryByText(copy.toolStatus.waiting)).not.toBeInTheDocument();
    rerender(
      <ChatTurn
        turn={{ ...turn, status: 'completed', assistant: 'Finished answer' }}
        teamName="Research team"
      />,
    );
    expect(screen.getByText(copy.completed)).toBeInTheDocument();
    expect(screen.getByText('Finished answer')).toBeInTheDocument();
  });
});

describe('ChatResponse safe streamed Markdown', () => {
  it.each([true, false])(
    'disables raw allowed-tag HTML without weakening genuine Markdown, streaming=%s',
    (active) => {
      const text =
        '<p id="test-chat-message" name="document">CLOBBER</p>\n\n<a href="https://example.com/raw">Raw link</a>\n\n<strong id="raw-strong">Raw strong</strong>\n\n**Genuine Markdown** and [Markdown source](https://example.com/source)';
      const { container } = renderWithProviders(
        <ChatResponse text={text} active={active} partial={active} />,
      );
      expect(
        container.querySelector('[id="test-chat-message"], [name="document"], #raw-strong'),
      ).toBeNull();
      expect(screen.queryByRole('link', { name: 'Raw link' })).not.toBeInTheDocument();
      expect(container.querySelector('strong, [data-streamdown=strong]')).toHaveTextContent(
        'Genuine Markdown',
      );
      expect(screen.getByRole('link', { name: 'Markdown source' })).toHaveAttribute(
        'href',
        'https://example.com/source',
      );
    },
  );

  it.each([
    'javascript:alert(1)',
    'data:text/html,unsafe',
    'file:///etc/passwd',
    'mailto:test@example.com',
    '/relative',
    '//example.com',
    'not a URL',
  ])('rejects unsafe or relative link %s', (url) => {
    expect(safeChatLink(url)).toBeUndefined();
  });

  it.each(['https://example.com/path?q=value', 'http://example.com/'])(
    'allows absolute web link %s',
    (url) => {
      expect(safeChatLink(url)).toBe(url);
    },
  );

  it('renders Markdown and code without raw HTML, remote media, or unsafe clickable links', async () => {
    const text =
      '# Summary\n\n**Strong** and *emphasis*.\n\n- First\n- Second\n\n[Verified source](https://example.com/source)\n\n[Unsafe](javascript:alert%281%29)\n\n[Local file](file:///etc/passwd)\n\n![Remote image](https://example.com/tracker.png)\n\n<script>window.exfiltrate()</script>\n<iframe src="https://example.com/frame"></iframe>\n<img src="https://example.com/pixel" onerror="alert(1)">\n\n```html\n<div>literal code</div>\n```';
    const { container } = renderWithProviders(
      <ChatResponse text={text} active={false} partial={false} />,
    );
    expect(screen.getByRole('heading', { name: 'Summary' })).toBeInTheDocument();
    await waitFor(() =>
      expect(container.querySelector('strong, [data-streamdown=strong]')).toHaveTextContent(
        'Strong',
      ),
    );
    expect(container.querySelector('em')).toHaveTextContent('emphasis');
    expect(within(screen.getByRole('list')).getAllByRole('listitem')).toHaveLength(2);
    const link = screen.getByRole('link', { name: 'Verified source' });
    expect(link).toHaveAttribute('href', 'https://example.com/source');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(link).toHaveAttribute('referrerpolicy', 'no-referrer');
    expect(screen.getAllByRole('link')).toHaveLength(1);
    expect(screen.queryByRole('link', { name: 'Unsafe' })).not.toBeInTheDocument();
    expect(container.querySelector('script, iframe, img, video, audio, object, embed')).toBeNull();
    await waitFor(() =>
      expect(container.querySelector('pre code')).toHaveTextContent('<div>literal code</div>'),
    );
    expect(container.querySelector('button')).toBeNull();
  });

  it('tolerates partial streaming syntax and settles into complete Markdown', async () => {
    const { rerender, container } = renderWithProviders(
      <ChatResponse text="A **partial answer" active partial />,
    );
    expect(container).toHaveTextContent('partial answer');
    rerender(
      <ChatResponse
        text="A **partial answer** with [source](https://example.com)."
        active={false}
        partial
      />,
    );
    await waitFor(() =>
      expect(container.querySelector('strong, [data-streamdown=strong]')).toHaveTextContent(
        'partial answer',
      ),
    );
    expect(screen.getByRole('link', { name: 'source' })).toHaveAttribute(
      'href',
      'https://example.com/',
    );
    rerender(<ChatResponse text="A **complete answer**." active={false} partial={false} />);
    await waitFor(() =>
      expect(container.querySelector('strong, [data-streamdown=strong]')).toHaveTextContent(
        'complete answer',
      ),
    );
  });

  it('renders streamed emphasis as the styled Streamdown strong element while suppressing probes across deltas', async () => {
    const { rerender, container } = renderWithProviders(
      <ChatResponse text={'## Sintesi\n\nUna risposta **in'} active partial />,
    );
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Sintesi' })).toBeVisible());
    rerender(
      <ChatResponse
        text={
          '## Sintesi\n\nUna risposta **in' +
          'crementale** con qualità.\n\n- Primo punto\n- Secondo punto\n\n[Documentazione](https://example.com/docs)\n\n![traccia](https://tracker.invalid/pixel.png)\n\n<script>window.bad = true</script>\n\n[pericoloso](javascript:alert(1))'
        }
        active
        partial
      />,
    );
    await waitFor(() =>
      expect(container.querySelector('[data-streamdown=strong]')).toHaveTextContent('incrementale'),
    );
    const link = screen.getByRole('link', { name: 'Documentazione' });
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(link).toHaveAttribute('referrerpolicy', 'no-referrer');
    expect(container.querySelector('img, iframe, script, video, audio, object, embed')).toBeNull();
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull();
    rerender(
      <ChatResponse
        text={
          '## Sintesi\n\nUna risposta **incrementale** con qualità.\n\n- Primo punto\n- Secondo punto\n\n[Documentazione](https://example.com/docs)\n\n![traccia](https://tracker.invalid/pixel.png)\n\n<script>window.bad = true</script>\n\n[pericoloso](javascript:alert(1))'
        }
        active={false}
        partial={false}
      />,
    );
    await waitFor(() =>
      expect(container.querySelector('[data-streamdown=strong]')).toHaveTextContent('incrementale'),
    );
    expect(container.querySelector('img, iframe, script, video, audio, object, embed')).toBeNull();
  });
});
