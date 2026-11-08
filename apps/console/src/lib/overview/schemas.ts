import { z } from 'zod';
import { laravelPageSchema } from '@/lib/api/request';

export const moneyLineSchema = z.object({
  currency: z.string(),
  amount: z.string(),
});

export type MoneyLine = z.infer<typeof moneyLineSchema>;

export const usageKeyBreakdownSchema = z.object({
  api_key_id: z.string(),
  totals: z.array(moneyLineSchema),
  invocation_count: z.number(),
  unknown_invocations: z.number(),
  not_submitted_invocations: z.number(),
  completion_count: z.number(),
  unknown_currency_observations: z.number(),
});

export type UsageKeyBreakdown = z.infer<typeof usageKeyBreakdownSchema>;

export const usageMediaTotalsSchema = z.object({
  totals: z.array(moneyLineSchema),
  priced_observations: z.number(),
  unknown_observations: z.number(),
  unknown_currency_observations: z.number(),
  by_api_key: z.array(usageKeyBreakdownSchema),
});

export type UsageMediaTotals = z.infer<typeof usageMediaTotalsSchema>;

export const usageProjectMediaTotalsSchema = z.object({
  totals: z.array(moneyLineSchema),
  priced_observations: z.number(),
  unknown_observations: z.number(),
  unknown_currency_observations: z.number(),
});

export const usageProjectBreakdownSchema = z.object({
  project_id: z.string(),
  totals: z.array(moneyLineSchema),
  invocation_count: z.number(),
  unknown_invocations: z.number(),
  not_submitted_invocations: z.number(),
  completion_count: z.number(),
  media: usageProjectMediaTotalsSchema,
});

export type UsageProjectBreakdown = z.infer<typeof usageProjectBreakdownSchema>;

export const usageReportDaySchema = z.object({
  date: z.string(),
  totals: z.array(moneyLineSchema),
  invocation_count: z.number(),
  unknown_invocations: z.number(),
  not_submitted_invocations: z.number(),
  completion_count: z.number(),
  by_api_key: z.array(usageKeyBreakdownSchema),
  media: usageMediaTotalsSchema,
  by_project: z.array(usageProjectBreakdownSchema).nullable(),
});

export type UsageReportDay = z.infer<typeof usageReportDaySchema>;

const emptyPhpRecordSchema = z.preprocess(
  (value) => (Array.isArray(value) && value.length === 0 ? {} : value),
  z.record(z.string(), z.unknown()),
);

export const projectLogEntrySchema = z.object({
  id: z.string(),
  project_id: z.string(),
  api_key_id: z.string().nullable(),
  actor_api_key_id: z.string().nullable(),
  chat_id: z.string(),
  workspace_id: z.string(),
  seq: z.number(),
  turn_id: z.string().nullable(),
  type: z.string(),
  ts: z.string(),
  agent: emptyPhpRecordSchema,
  data: emptyPhpRecordSchema,
});

export type ProjectLogEntry = z.infer<typeof projectLogEntrySchema>;

export const usageReportPageSchema = laravelPageSchema(usageReportDaySchema);

export const projectLogPageSchema = laravelPageSchema(projectLogEntrySchema);
