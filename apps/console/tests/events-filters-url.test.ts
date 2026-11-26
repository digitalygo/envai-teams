import { describe, expect, it } from 'vitest';
import { eventsFilterParams, parseEventsFilters } from '@/lib/activity/events-url';
import { emptyActivityLogFilters } from '@/lib/activity/service';

function parse(query: string) {
  return parseEventsFilters(new URLSearchParams(query));
}

function parsed(query: string) {
  const result = parse(query);
  if (!result.ok) {
    throw new Error(`expected valid filters for: ${query}`);
  }
  return result.filters;
}

describe('events filter URL parsing', () => {
  it('reads an empty query as an empty selection', () => {
    expect(parsed('')).toEqual(emptyActivityLogFilters());
  });

  it('reads legacy scalar type, api_key_id and chat_id as one-element selections', () => {
    expect(parsed('type=turn.completed&api_key_id=key-1&chat_id=chat-1')).toEqual({
      types: ['turn.completed'],
      workspaceIds: [],
      apiKeyIds: ['key-1'],
      chatId: 'chat-1',
    });
  });

  it('reads indexed plural keys and bare appended forms in canonical order', () => {
    expect(
      parsed('types[1]=beta&types[0]=alpha&workspace_ids[]=wsp-a&api_key_ids[0]=key-a'),
    ).toEqual({
      types: ['alpha', 'beta'],
      workspaceIds: ['wsp-a'],
      apiKeyIds: ['key-a'],
      chatId: '',
    });
    expect(parsed('types[]=gamma&types[]=alpha')).toEqual({
      types: ['alpha', 'gamma'],
      workspaceIds: [],
      apiKeyIds: [],
      chatId: '',
    });
  });

  it('dedupes and sorts valid selected values for stable URLs', () => {
    expect(
      parsed('types[]=beta&types[]=alpha&types[]=beta&api_key_ids[0]=key-b&api_key_ids[1]=key-a'),
    ).toEqual({
      types: ['alpha', 'beta'],
      workspaceIds: [],
      apiKeyIds: ['key-a', 'key-b'],
      chatId: '',
    });
  });

  it('ignores unrelated scope, window and pagination keys', () => {
    expect(
      parsed('company=cmp-1&project=prj-1&from=2026-10-01&to=2026-10-07&page=2&view=events'),
    ).toEqual(emptyActivityLogFilters());
  });

  it.each([
    'types=alpha',
    'types[first]=alpha',
    'types[0][]=alpha',
    'types[00]=alpha',
    'types[-1]=alpha',
    'types[0]=alpha&types[0]=beta',
    'types[0]=alpha&types[2]=gamma',
    'types[]=alpha&types[0]=beta',
    'types[]=&from=2026-10-01',
    'types[]=   ',
    `types[]=${'a'.repeat(81)}`,
    'workspace_ids=wsp-a',
    'workspace_ids[first]=wsp-a',
    'workspace_ids[]=',
    `workspace_ids[]=${'w'.repeat(31)}`,
    'api_key_ids=key-a',
    'api_key_ids[]=',
    `api_key_ids[]=${'k'.repeat(31)}`,
    'type=alpha&types[]=beta',
    'api_key_id=key-a&api_key_ids[]=key-b',
    'type=alpha&type=beta',
    'type[0]=alpha',
    'chat_id[0]=chat-a',
    'api_key_id=key-a&api_key_id=key-b',
    'chat_id=chat-a&chat_id=chat-b',
    'chat_id=',
    `chat_id=${'c'.repeat(31)}`,
    'type=',
    'api_key_id=',
  ])('rejects malformed, conflicting, gapped, empty or oversized URL filters: %s', (query) => {
    const result = parse(query);
    expect(result.ok).toBe(false);
    if (result.ok) return;
    expect(result.reason).toBe('invalid');
  });

  it('accepts exactly fifty values per dimension and rejects fifty-one', () => {
    const fifty = Array.from({ length: 50 }, (_, index) => `type.${index}`)
      .map((value, index) => `types[${index}]=${value}`)
      .join('&');
    expect(parsed(fifty).types).toHaveLength(50);
    const fiftyOne = `${fifty}&types[50]=type.50`;
    expect(parse(fiftyOne).ok).toBe(false);
  });

  it.each([
    'api_key_ids[0]=envai_sk_placeholder',
    'api_key_ids[1]=envai_sk_placeholder',
    'api_key_ids[]=envai_sk_placeholder&api_key_ids[]=key-b',
    'api_key_id=envai_sk_placeholder',
  ])('fails closed on a secret-looking key value in any position: %s', (query) => {
    const result = parse(query);
    expect(result.ok).toBe(false);
    if (result.ok) return;
    expect(result.reason).toBe('secret');
  });

  it('keeps a valid selected type from a legacy link even without a catalog', () => {
    expect(parsed('type=future.event').types).toEqual(['future.event']);
    expect(parsed('types[0]=future.event').types).toEqual(['future.event']);
  });
});

describe('events filter URL building', () => {
  it('builds indexed flat keys and omits empty dimensions', () => {
    expect(
      eventsFilterParams({
        types: ['beta', 'alpha'],
        workspaceIds: [],
        apiKeyIds: ['key-a'],
        chatId: 'chat-a',
      }),
    ).toEqual({
      'types[0]': 'alpha',
      'types[1]': 'beta',
      'api_key_ids[0]': 'key-a',
      chat_id: 'chat-a',
    });
  });

  it('round-trips built params through the parser', () => {
    const filters = {
      types: ['alpha', 'beta'],
      workspaceIds: ['wsp-a', 'wsp-b'],
      apiKeyIds: ['key-a', 'key-b'],
      chatId: 'chat-a',
    };
    const params = new URLSearchParams(eventsFilterParams(filters));
    expect(parseEventsFilters(params)).toEqual({ ok: true, filters });
  });
});
