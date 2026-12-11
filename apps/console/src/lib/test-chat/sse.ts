import { ChatTransportError } from './errors';
import { parseChatEvent, type ChatEvent } from './events';

export const maximumSseFrameBytes = 1024 * 1024;

export function createChatEventParser(onEvent: (event: ChatEvent) => void) {
  const encoder = new TextEncoder();
  let pending = '';
  let data: string[] = [];
  let frameBytes = 0;

  function consumeLine(line: string) {
    frameBytes += encoder.encode(line).byteLength + 1;
    if (frameBytes > maximumSseFrameBytes) {
      throw new ChatTransportError('protocol');
    }
    if (line === '') {
      const payload = data.join('\n');
      data = [];
      frameBytes = 0;
      if (payload === '') {
        return;
      }
      let value: unknown;
      try {
        value = JSON.parse(payload) as unknown;
      } catch {
        throw new ChatTransportError('protocol');
      }
      onEvent(parseChatEvent(value));
      return;
    }
    if (line.startsWith('data:')) {
      data.push(line.slice(5).replace(/^ /, ''));
    } else if (line === 'data') {
      data.push('');
    }
  }

  return {
    push(chunk: string) {
      pending += chunk;
      let start = 0;
      for (let index = 0; index < pending.length; index += 1) {
        const character = pending[index];
        if (character !== '\n' && character !== '\r') {
          continue;
        }
        if (character === '\r' && index === pending.length - 1) {
          break;
        }
        consumeLine(pending.slice(start, index));
        if (character === '\r' && pending[index + 1] === '\n') {
          index += 1;
        }
        start = index + 1;
      }
      pending = pending.slice(start);
      if (frameBytes + encoder.encode(pending).byteLength > maximumSseFrameBytes) {
        throw new ChatTransportError('protocol');
      }
    },
    finish() {
      if (pending.endsWith('\r')) {
        consumeLine(pending.slice(0, -1));
        pending = '';
      }
      if (data.length !== 0 || pending.trim() !== '') {
        throw new ChatTransportError('protocol');
      }
    },
  };
}
