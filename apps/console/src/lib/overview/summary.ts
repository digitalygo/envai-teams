import type { MoneyLine, ProjectLogEntry, UsageReportDay } from './schemas';

export type UsageDaySummary = {
  spend: readonly MoneyLine[];
  providerCost: readonly MoneyLine[];
  invocations: number;
  unknownInvocations: number;
  notSubmittedInvocations: number;
  turns: number;
  mediaSpend: readonly MoneyLine[];
  mediaPricedObservations: number;
  mediaUnknownObservations: number;
  mediaUnknownCurrencyObservations: number;
};

export function summarizeUsageDay(day: UsageReportDay): UsageDaySummary {
  return {
    spend: day.customer_cost ? [day.customer_cost] : [],
    providerCost: day.provider_cost ? [day.provider_cost] : [],
    invocations: day.invocation_count,
    unknownInvocations: day.unknown_invocations,
    notSubmittedInvocations: day.not_submitted_invocations,
    turns: day.completion_count,
    mediaSpend: day.media.customer_cost ? [day.media.customer_cost] : [],
    mediaPricedObservations: day.media.priced_observations,
    mediaUnknownObservations: day.media.unknown_observations,
    mediaUnknownCurrencyObservations: day.media.unknown_currency_observations,
  };
}

export function logAgentRole(entry: ProjectLogEntry): string | null {
  const role = entry.agent['role'];
  return typeof role === 'string' && role !== '' ? role : null;
}
