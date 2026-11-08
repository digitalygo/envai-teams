import type { ActivityWindow } from '@/lib/activity/service';
import { validateActivityWindow } from '@/lib/activity/summary';
import { utcDaysAgo, utcToday } from '@/lib/overview/service';

export function isSafeReportKeyId(value: string): boolean {
  return !/^(?:envai_sk_|sk-(?:or-v\d-|proj-|svcacct-|ant-|[a-z0-9]{20})|bearer\s|eyJ[a-z0-9_-]*\.)/i.test(
    value.trim(),
  );
}

export function readActivityWindow(params: Pick<URLSearchParams, 'get'>): ActivityWindow | null {
  const from = params.get('from');
  const to = params.get('to');
  if (from === null && to === null) {
    return { from: utcDaysAgo(29), to: utcToday() };
  }
  return from !== null && to !== null && validateActivityWindow(from, to) ? { from, to } : null;
}

export function activityReportParams(
  window: ActivityWindow,
  apiKeyId = '',
): Record<string, string> {
  return {
    from: window.from,
    to: window.to,
    ...(apiKeyId === '' ? {} : { api_key_id: apiKeyId }),
  };
}
