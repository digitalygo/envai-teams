import { z } from 'zod';
import { laravelPageSchema } from '@/lib/api/request';

const customerCostSchema = z
  .object({
    currency: z.literal('EUR'),
    amount: z.string().regex(/^[0-9]{1,18}(?:\.[0-9]{1,12})?$/),
  })
  .nullish()
  .catch(null);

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
  customer_cost: customerCostSchema,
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
  customer_cost: customerCostSchema,
  provider_cost: customerCostSchema,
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

const observedCallCostSchema = z.object({
  currency: z.string().regex(/^[A-Z]{3}$/),
  amount: z.string().regex(/^[0-9]{1,18}(?:\.[0-9]{1,12})?$/),
});

export const recentCallSchema = z.object({
  id: z.string().min(1),
  started_at: z.iso.datetime({ offset: true }),
  model: z.string().nullable(),
  provider: z.string().min(1),
  input_tokens: z.number().int().nonnegative().nullable(),
  output_tokens: z.number().int().nonnegative().nullable(),
  cost: observedCallCostSchema.nullable(),
  cost_provenance: z.enum(['provider_reported', 'tariff_calculated']).nullish(),
  customer_cost: customerCostSchema,
});
export type RecentCall = z.infer<typeof recentCallSchema>;
export const recentCallsSchema = z.array(recentCallSchema).max(5);

export const usageReportPageSchema = laravelPageSchema(usageReportDaySchema);

export const projectLogPageSchema = laravelPageSchema(projectLogEntrySchema);
