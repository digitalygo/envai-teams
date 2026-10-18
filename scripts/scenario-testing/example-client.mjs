import { createPublicKey, verify } from 'node:crypto';

export function canonicalJson(value) {
  if (typeof value === 'string') {
    if (!value.isWellFormed()) throw new Error('Tool arguments contain invalid Unicode');
    return JSON.stringify(value);
  }
  if (value === null || typeof value === 'boolean') return JSON.stringify(value);
  if (typeof value === 'number' && Number.isFinite(value)) return JSON.stringify(value);
  if (Array.isArray(value)) return `[${Array.from(value, canonicalJson).join(',')}]`;
  if (value && Object.getPrototypeOf(value) === Object.prototype) {
    return `{${Object.keys(value).sort().map(key => `${canonicalJson(key)}:${canonicalJson(value[key])}`).join(',')}}`;
  }
  throw new Error('Tool arguments must contain only JSON values');
}

export function requestPayload(request) {
  return `${request.call_id}\n${request.tool_name}\n${canonicalJson(request.args)}`;
}

export function serviceUrl(value) {
  const url = new URL(value);
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) {
    throw new Error('Service URL must be HTTP or HTTPS without credentials, query or fragment');
  }
  return url;
}

export function createToolVerifier({ jwksUrl, fetchImpl = fetch }) {
  const trustedUrl = serviceUrl(jwksUrl);
  let keys = new Map();
  let refresh;

  async function refreshKeys(signal) {
    if (!refresh) {
      refresh = (async () => {
        const response = await fetchImpl(trustedUrl, { redirect: 'error', signal });
        if (!response.ok) throw new Error(`JWKS request failed: HTTP ${response.status}`);
        const document = await response.json();
        if (!Array.isArray(document.keys)) throw new Error('Invalid JWKS document');
        keys = new Map(document.keys.map(key => [key.kid, key]));
      })().finally(() => { refresh = undefined; });
    }
    await refresh;
  }

  return async function verifyToolRequest(request, signal) {
    const signature = request?.signature;
    if (request?.kind !== 'client' || !/^tc_[0-9A-HJKMNP-TV-Z]{26}$/i.test(request.call_id)
      || !/^[a-z][a-z0-9_]{0,254}$/.test(request.tool_name)
      || !request.args || Object.getPrototypeOf(request.args) !== Object.prototype
      || signature?.alg !== 'EdDSA' || typeof signature.kid !== 'string' || !signature.kid
      || typeof signature.sig !== 'string' || !/^[A-Za-z0-9_-]{86}$/.test(signature.sig)) {
      throw new Error('Malformed signed client tool request');
    }
    if (!keys.has(signature.kid)) await refreshKeys(signal);
    const key = keys.get(signature.kid);
    if (!key || key.kty !== 'OKP' || key.crv !== 'Ed25519'
      || (key.alg && key.alg !== 'EdDSA') || (key.use && key.use !== 'sig')
      || typeof key.x !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(key.x)) {
      throw new Error('No matching Ed25519 signing key');
    }
    const bytes = Buffer.from(signature.sig, 'base64url');
    if (bytes.toString('base64url') !== signature.sig
      || !verify(null, Buffer.from(requestPayload(request)), createPublicKey({ key, format: 'jwk' }), bytes)) {
      throw new Error('Client tool signature verification failed');
    }
    return request;
  };
}

export async function* readEvents(body) {
  if (!body) throw new Error('Event stream has no response body');
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true });
      const blocks = buffer.split(/\r?\n\r?\n/);
      buffer = blocks.pop();
      if (done && buffer) blocks.push(buffer);
      for (const block of blocks) {
        const data = block.split(/\r?\n/).filter(line => line.startsWith('data:'))
          .map(line => line.slice(5).replace(/^ /, '')).join('\n');
        if (data) yield JSON.parse(data);
      }
      if (done) return;
    }
  } finally {
    await reader.cancel();
    reader.releaseLock();
  }
}

export function createConsumer({ apiUrl, apiKey, chatId, jwksUrl, dispatch, fetchImpl = fetch, signal }) {
  const origin = serviceUrl(apiUrl);
  if (typeof apiKey !== 'string' || !apiKey || typeof chatId !== 'string' || !chatId) {
    throw new Error('An API key and chat ID are required');
  }
  const verifyToolRequest = createToolVerifier({ jwksUrl, fetchImpl });
  const calls = new Map();
  const events = new Map();
  const state = { lastSequence: 0, replayedToolRequests: 0, submittedOutputs: 0 };
  const prefix = `/api/v1/atp/v3/chats/${encodeURIComponent(chatId)}`;

  async function request(path, { method = 'GET', body, accept = 'application/json' } = {}) {
    const response = await fetchImpl(new URL(path, origin), {
      method,
      redirect: 'error',
      signal,
      headers: {
        Authorization: `Bearer ${apiKey}`,
        'X-Envai-Contract-Version': '3',
        Accept: accept,
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    if (!response.ok) {
      const error = await response.json().catch(() => ({}));
      if (response.status === 409 && error.error?.code === 'tool_already_resolved' && path.endsWith('/tool-output')) {
        return response;
      }
      throw new Error(`ATP request failed: HTTP ${response.status}`);
    }
    if (response.headers.get('X-Envai-Contract-Version') !== '3') {
      throw new Error('Gateway did not acknowledge ATP v3');
    }
    return response;
  }

  async function handleTool(event) {
    const verified = await verifyToolRequest(event.data, signal);
    const fingerprint = requestPayload(verified);
    let entry = calls.get(verified.call_id);
    if (entry) {
      if (entry.fingerprint !== fingerprint) throw new Error('Replayed call ID has different arguments');
      state.replayedToolRequests += 1;
    } else {
      entry = {
        fingerprint,
        output: Promise.resolve().then(() => dispatch(verified.tool_name, structuredClone(verified.args), event))
          .then(output => {
            const serialized = JSON.stringify(output);
            if (serialized === undefined) throw new Error('Tool returned no JSON output');
            return { output: serialized, is_error: false };
          })
          .catch(() => ({ output: JSON.stringify({ code: 'application_error', message: 'Local tool handler failed' }), is_error: true })),
      };
      calls.set(verified.call_id, entry);
    }
    if (!entry.submission) {
      entry.submission = entry.output.then(output => request(`${prefix}/tool-output`, {
        method: 'POST', body: { call_id: verified.call_id, ...output },
      })).then(() => { state.submittedOutputs += 1; }).catch(error => {
        entry.submission = undefined;
        throw error;
      });
    }
    await entry.submission;
  }

  async function handleEvent(event) {
    if (event.v !== 3 || event.chat_id !== chatId) throw new Error('Unexpected ATP version or chat scope');
    if (event.type === 'ping') return;
    if (!Number.isSafeInteger(event.seq) || event.seq < 1) throw new Error('Invalid event sequence');
    if (event.seq > state.lastSequence + 1) throw new Error('Event replay gap: reconnect or restore chat context');
    const previous = events.get(event.seq);
    if (previous && previous.id !== event.id) throw new Error('Event sequence was reused; reset replay state');
    if (event.type === 'agent.tool.request') await handleTool(event);
    if (!previous) events.set(event.seq, event);
    state.lastSequence = Math.max(state.lastSequence, event.seq);
  }

  async function streamUntil({ after = state.lastSequence, until }) {
    const response = await request(`${prefix}/events?after=${after}`, { accept: 'text/event-stream' });
    for await (const event of readEvents(response.body)) {
      await handleEvent(event);
      if (until(event)) return event;
    }
    throw new Error('Event stream ended before the expected event');
  }

  return {
    state,
    events,
    handleEvent,
    streamUntil,
    async sendMessage(message) {
      const response = await request(`${prefix}/messages`, { method: 'POST', body: { message } });
      const accepted = await response.json();
      if (!accepted.turn_id) throw new Error('Gateway did not return a turn ID');
      return accepted.turn_id;
    },
    async cancel() {
      await request(`${prefix}/cancel`, { method: 'POST', body: {} });
    },
  };
}

export function createOrderApplication() {
  const orders = new Map([
    ['ORD-1001', Object.freeze({ order_id: 'ORD-1001', status: 'shipped', tracking: 'TRACK-1001' })],
    ['ORD-1002', Object.freeze({ order_id: 'ORD-1002', status: 'processing', tracking: null })],
  ]);
  const state = { handlerCalls: 0 };
  return {
    state,
    async dispatch(toolName, args) {
      if (toolName !== 'lookup_order' || typeof args.order_id !== 'string' || Object.keys(args).some(key => key !== 'order_id')) {
        throw new Error('Unsupported tool or invalid arguments');
      }
      state.handlerCalls += 1;
      return structuredClone(orders.get(args.order_id) ?? { order_id: args.order_id, status: 'not_found', tracking: null });
    },
  };
}
