import { beforeEach, describe, expect, it } from 'vitest';
import {
  projectLogPageSchema,
  usageReportDaySchema,
  usageReportPageSchema,
  type ProjectLogEntry,
} from '@/lib/overview/schemas';
import {
  getProjectLogs,
  getProjectUsage,
  overviewLogsQueryKey,
  overviewUsageQueryKey,
  overviewLogsWindowDays,
  utcDateString,
  utcDaysAgo,
  utcToday,
} from '@/lib/overview/service';
import { logAgentRole, summarizeUsageDay } from '@/lib/overview/summary';
import { formatUtcDateTime } from '@/lib/format-date';
import { headerValue } from './mock-api';
import { setTenancyMock, testCompany, testProject } from './helpers';
import { logEntry, reportPage, setOverviewMock, usageDay } from './overview-fixtures';

beforeEach(() => {
  setTenancyMock();
});

describe('overview windows', () => {
  it('formats UTC calendar days and keeps the bounded window', () => {
    expect(utcToday()).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(utcDateString(new Date('2026-10-22T23:59:59Z'))).toBe('2026-10-22');
    expect(utcDaysAgo(0)).toBe(utcToday());
    expect(overviewLogsWindowDays).toBe(7);
    expect(utcDaysAgo(overviewLogsWindowDays - 1) <= utcToday()).toBe(true);
  });

  it('formats report timestamps in UTC and rejects invalid values', () => {
    expect(formatUtcDateTime('2026-03-08T10:15:00Z')).toContain('2026');
    expect(formatUtcDateTime('non-una-data')).toBeNull();
  });

  it('namespaces the report query keys by scope and window', () => {
    const scope = { companyId: testCompany.id, projectId: testProject.id };
    expect(overviewUsageQueryKey(scope, '2026-10-22', '2026-10-22')).toEqual([
      'management',
      testCompany.id,
      testProject.id,
      'overview',
      'usage',
      '2026-10-22',
      '2026-10-22',
    ]);
    expect(overviewLogsQueryKey(scope, '2026-10-16', '2026-10-22')).toContain('logs');
  });
});

describe('overview report schemas', () => {
  it('types the paginated usage envelope with exact decimal strings', () => {
    const day = usageDay({
      totals: [{ currency: 'USD', amount: '1.250000000000' }],
      invocation_count: 1,
      completion_count: 1,
    });
    const page = usageReportPageSchema.parse(reportPage([day]));

    expect(page.meta.total).toBe(1);
    expect(page.data[0]?.totals).toEqual([{ currency: 'USD', amount: '1.250000000000' }]);
    expect(page.data[0]?.by_project).toBeNull();
  });

  it('normalizes empty sanitized metadata and keeps typed log fields', () => {
    const page = projectLogPageSchema.parse(
      reportPage([{ ...logEntry(), agent: [], data: [] }, logEntry()]),
    );

    expect(page.data[0]?.agent).toEqual({});
    expect(page.data[0]?.data).toEqual({});
    expect(page.data[1]?.agent).toEqual({ id: logEntry().agent.id, role: 'primary' });
    expect(page.data[1]?.turn_id).toBe('cmpl_01j5overviewturn000000a');
  });

  it('rejects log entries that carry content instead of metadata', () => {
    const rejected = projectLogPageSchema.safeParse(
      reportPage([{ ...logEntry(), ts: 42, agent: 'primary' }]),
    );
    const rejectedDay = usageReportDaySchema.safeParse({
      ...usageDay(),
      totals: [{ currency: 'USD', amount: 3 }],
    });

    expect(rejected.success).toBe(false);
    expect(rejectedDay.success).toBe(false);
  });
});

describe('overview report service', () => {
  it('reads the usage report with the project header and unwrapped days', async () => {
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      usage: [usageDay({ invocation_count: 4 })],
    });

    const days = await getProjectUsage({
      projectId: testProject.id,
      from: '2026-10-22',
      to: '2026-10-22',
      perPage: 1,
    });

    expect(days).toHaveLength(1);
    expect(days[0]?.invocation_count).toBe(4);
    const request = mock.requests.find((entry) => entry.url.endsWith('/usage'));
    expect(request?.url).toBe(`/projects/${testProject.id}/usage`);
    expect(request?.params).toEqual({ from: '2026-10-22', to: '2026-10-22', per_page: 1 });
    expect(headerValue(request?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
  });

  it('reads the recent logs with the bounded window and unwrapped entries', async () => {
    const mock = setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      logs: [logEntry({ type: 'turn.control' }), logEntry({ id: 'evt_01j5overviewevent000000b' })],
    });

    const entries = await getProjectLogs({
      projectId: testProject.id,
      from: '2026-10-16',
      to: '2026-10-22',
      perPage: 5,
    });

    expect(entries.map((entry) => entry.type)).toEqual(['turn.control', 'turn.completed']);
    const request = mock.requests.find((entry) => entry.url.endsWith('/logs'));
    expect(request?.params).toEqual({ from: '2026-10-16', to: '2026-10-22', per_page: 5 });
    expect(headerValue(request?.headers ?? {}, 'x-envai-project-id')).toBe(testProject.id);
  });

  it('surfaces report failures as api errors', async () => {
    setOverviewMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      logs: { status: 503, data: { error: { type: 'server_error', message: 'down' } } },
    });

    await expect(
      getProjectLogs({
        projectId: testProject.id,
        from: '2026-10-16',
        to: '2026-10-22',
        perPage: 5,
      }),
    ).rejects.toMatchObject({ kind: 'unavailable' });
  });
});

describe('overview summary', () => {
  it('selects observed values without aggregating money across currencies or sources', () => {
    const day = usageDay({
      totals: [
        { currency: 'EUR', amount: '0.100000000000' },
        { currency: 'USD', amount: '1.250000000000' },
      ],
      invocation_count: 3,
      unknown_invocations: 1,
      not_submitted_invocations: 2,
      completion_count: 4,
      media: {
        totals: [{ currency: 'USD', amount: '2.500000000000' }],
        priced_observations: 2,
        unknown_observations: 1,
        unknown_currency_observations: 3,
        by_api_key: [],
      },
    });

    const summary = summarizeUsageDay(day);

    expect(summary.spend).toEqual(day.totals);
    expect(summary.mediaSpend).toEqual(day.media.totals);
    expect(summary.invocations).toBe(3);
    expect(summary.unknownInvocations).toBe(1);
    expect(summary.notSubmittedInvocations).toBe(2);
    expect(summary.turns).toBe(4);
    expect(summary.mediaPricedObservations).toBe(2);
    expect(summary.mediaUnknownObservations).toBe(1);
    expect(summary.mediaUnknownCurrencyObservations).toBe(3);
  });

  it('reads the agent role only when the sanitized metadata carries one', () => {
    const withRole: ProjectLogEntry = logEntry();
    const withoutRole: ProjectLogEntry = logEntry({ agent: {} });
    const emptyRole: ProjectLogEntry = logEntry({ agent: { role: '' } });

    expect(logAgentRole(withRole)).toBe('primary');
    expect(logAgentRole(withoutRole)).toBeNull();
    expect(logAgentRole(emptyRole)).toBeNull();
  });
});
