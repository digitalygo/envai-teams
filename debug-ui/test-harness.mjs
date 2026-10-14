import vm from 'node:vm';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

export const indexHtmlPath = fileURLToPath(new URL('./index.html', import.meta.url));

export function extractInlineScript(html) {
  const open = html.indexOf('<script>') + '<script>'.length;
  const close = html.lastIndexOf('</script>');
  if (open < '<script>'.length || close < open) {
    throw new Error('index.html has no inline script block');
  }
  const source = html.slice(open, close);
  const htmlLineOffset = (html.slice(0, open).match(/\n/g) || []).length;
  return { source, htmlLineOffset };
}

class FakeElement {
  constructor(tagName) {
    this.tagName = tagName;
    this.children = [];
    this.listeners = new Map();
    this.attributes = new Map();
    this.className = '';
    this.textContent = '';
    this.value = '';
    this.title = '';
    this.type = '';
    this.placeholder = '';
    this.hidden = false;
    this.disabled = false;
    this.checked = false;
    this.scrollTop = 0;
    this.scrollHeight = 0;
  }

  append(...nodes) {
    this.children.push(...nodes);
  }

  replaceChildren(...nodes) {
    this.children = [...nodes];
  }

  addEventListener(type, handler) {
    const handlers = this.listeners.get(type) || [];
    handlers.push(handler);
    this.listeners.set(type, handlers);
  }

  dispatch(type) {
    const event = { preventDefault() {} };
    for (const handler of this.listeners.get(type) || []) {
      handler(event);
    }
  }

  setAttribute(name, value) {
    this.attributes.set(name, value);
  }

  reset() {
    this.value = '';
    this.checked = false;
  }

  set innerHTML(value) {
    throw new Error('innerHTML is forbidden in debug ui rendering');
  }
}

function createDocument() {
  const registry = new Map();
  return {
    querySelector(selector) {
      if (!registry.has(selector)) {
        registry.set(selector, new FakeElement('element'));
      }
      return registry.get(selector);
    },
    createElement(tagName) {
      return new FakeElement(tagName);
    },
    createTextNode(text) {
      const node = new FakeElement('#text');
      node.textContent = text;
      return node;
    }
  };
}

export function flattenText(node) {
  if (!node) {
    return '';
  }
  const own = typeof node.textContent === 'string' ? node.textContent : '';
  return own + (node.children || []).map(flattenText).join('');
}

export function jsonResponse(status, body, headers = { 'X-Envai-Contract-Version': '3' }) {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(headers),
    async text() {
      return body === null || body === undefined ? '' : JSON.stringify(body);
    }
  };
}

export function errorResponse(status, code, message) {
  return jsonResponse(status, { error: { type: 'error', code, message, details: null } });
}

export function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

export function sseResponse(chunks, headers = { 'X-Envai-Contract-Version': '3' }) {
  const encoder = new TextEncoder();
  let index = 0;
  return {
    ok: true,
    status: 200,
    headers: new Headers(headers),
    async text() {
      return '';
    },
    body: {
      getReader() {
        return {
          async read() {
            if (index >= chunks.length) {
              return { done: true, value: undefined };
            }
            const value = encoder.encode(chunks[index]);
            index += 1;
            return { done: false, value };
          }
        };
      }
    }
  };
}

export function attachTestChat(ui) {
  const state = ui.state();
  state.selectedWorkspace = { id: 'ws_1', name: 'Workspace' };
  state.selectedChat = { id: 'cht_test', name: 'Chat', team_id: 'team_1' };
  return state;
}

export function makeFeeder(ui) {
  let seq = 0;
  return partial => {
    seq += 1;
    const event = makeEvent({ seq, ...partial });
    ui.invoke('addEvent', event);
    return event;
  };
}

export function createUi({ fetch: fetchImpl } = {}) {
  const html = readFileSync(indexHtmlPath, 'utf8');
  const { source, htmlLineOffset } = extractInlineScript(html);
  const document = createDocument();
  const storage = new Map();
  let handler = fetchImpl || (async url => {
    throw new Error(`fetch not stubbed for ${url}`);
  });
  const sandbox = {
    document,
    window: {
      localStorage: {
        getItem(key) {
          return storage.has(key) ? storage.get(key) : null;
        },
        setItem(key, value) {
          storage.set(key, String(value));
        }
      }
    },
    fetch: (...args) => handler(...args),
    Headers,
    AbortController,
    TextDecoder
  };
  const context = vm.createContext(sandbox);
  const script = new vm.Script(source, { filename: indexHtmlPath, lineOffset: htmlLineOffset });
  script.runInContext(context);
  return {
    context,
    html,
    source,
    htmlLineOffset,
    elements: vm.runInContext('elements', context),
    state: () => vm.runInContext('state', context),
    invoke(name, ...args) {
      return vm.runInContext(name, context)(...args);
    },
    evaluate(expression) {
      return vm.runInContext(expression, context);
    },
    setFetch(next) {
      handler = next;
    }
  };
}

export function makeEvent(partial = {}) {
  return {
    v: 2,
    id: `evt_test_${partial.seq ?? 0}`,
    seq: partial.seq ?? 1,
    ts: '2026-09-30T10:00:00Z',
    chat_id: 'cht_test',
    turn_id: 'cmpl_turn_1',
    agent: null,
    type: 'ping',
    data: {},
    ...partial
  };
}

export function agentRef(overrides = {}) {
  return {
    instance_id: 'ag_root_1',
    name: 'orchestrator',
    role: 'orchestrator',
    parent_id: null,
    ...overrides
  };
}

export function usage(overrides = {}) {
  return {
    input_tokens: 10,
    output_tokens: 5,
    cost_usd: 0.5,
    duration_ms: 1000,
    ...overrides
  };
}
