import { z } from 'zod';
import { laravelPageSchema } from '@/lib/api/request';

export const moneyAmountSchema = z.string().regex(/^-?[0-9]+\.[0-9]{1,12}$/);

export const moneyInputSchema = z.string().regex(/^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/);

export const autoRechargeStateSchema = z.enum([
  'disabled',
  'idle',
  'armed',
  'submitting',
  'pending',
  'unknown',
]);

export type AutoRechargeState = z.infer<typeof autoRechargeStateSchema>;

export const autoRechargeSchema = z.object({
  enabled: z.boolean(),
  amount: moneyAmountSchema,
  threshold: moneyAmountSchema,
  state: autoRechargeStateSchema,
  consent_version: z.string().nullable(),
});

export type AutoRecharge = z.infer<typeof autoRechargeSchema>;

export const walletCapabilitySchema = z.object({
  configured: z.boolean(),
  reason: z.string().nullish(),
  version: z.string().nullish(),
});

export type WalletCapability = z.infer<typeof walletCapabilitySchema>;

export const financialStateSchema = z.enum(['normal', 'review_required']);

export type FinancialState = z.infer<typeof financialStateSchema>;

export const walletSchema = z.object({
  company_id: z.string().min(1),
  currency: z.literal('EUR'),
  balance: moneyAmountSchema.nullable(),
  reserved: moneyAmountSchema.nullable(),
  available: moneyAmountSchema.nullable(),
  revision: z.number().int().min(0),
  enabled: z.boolean(),
  payments_configured: z.boolean(),
  payment_method_configured: z.boolean(),
  financial_state: financialStateSchema.nullish(),
  financial_review_reason: z.string().min(1).max(80).nullish(),
  auto_recharge: autoRechargeSchema,
  capability: walletCapabilitySchema.nullish(),
});

export type Wallet = z.infer<typeof walletSchema>;

export const topupQuoteSchema = z.object({
  credit_amount: moneyAmountSchema,
  amount_before_tax: moneyAmountSchema,
  currency: z.literal('EUR'),
  quote_version: z.string().min(1),
  tax_status: z.string().min(1),
});

export type TopupQuote = z.infer<typeof topupQuoteSchema>;

export const topupCheckoutSchema = z.object({
  topup_id: z.string().min(1),
  checkout_url: z.string().min(1),
  credit_amount: z.string().min(1),
  amount_before_tax: z.string().min(1),
  currency: z.literal('EUR'),
  quote_version: z.string().min(1),
  tax_status: z.string().min(1),
});

export type TopupCheckout = z.infer<typeof topupCheckoutSchema>;

export const paymentMethodSetupSchema = z.object({
  setup_id: z.string().min(1),
  checkout_url: z.string().min(1),
  consent_version: z.string().min(1),
});

export type PaymentMethodSetup = z.infer<typeof paymentMethodSetupSchema>;

export const resetScheduleSchema = z.object({
  unit: z.enum(['hour', 'day', 'week', 'month']),
  every: z.number().int().min(1),
  anchor_at: z.string().min(1),
  timezone: z.string().min(1),
});

export type ResetSchedule = z.infer<typeof resetScheduleSchema>;

export const spendPeriodSchema = z.object({
  starts_at: z.string().min(1),
  ends_at: z.string().nullish(),
  spent: moneyAmountSchema,
  reserved: moneyAmountSchema,
  remaining: moneyAmountSchema.nullish(),
  reset_version: z.number().int(),
});

export type SpendPeriod = z.infer<typeof spendPeriodSchema>;

export const spendLimitSchema = z.object({
  scope: z.enum(['project', 'api_key']),
  scope_id: z.string().min(1),
  project_id: z.string().min(1),
  api_key_id: z.string().nullish(),
  amount: moneyAmountSchema.nullable(),
  reset: resetScheduleSchema.nullable(),
  period: spendPeriodSchema.nullish(),
  can_manage: z.boolean(),
});

export type SpendLimit = z.infer<typeof spendLimitSchema>;

export const transactionSchema = z.object({
  id: z.string().min(1),
  kind: z.enum([
    'consumption',
    'consumption_adjustment',
    'topup_credit',
    'topup_reversal',
    'adjustment',
  ]),
  amount: moneyAmountSchema,
  currency: z.literal('EUR'),
  status: z.string().min(1),
  created_at: z.string().min(1),
  credit_amount: moneyAmountSchema.optional(),
  amount_paid: z.string().nullish(),
  tax_amount: z.string().nullish(),
});

export type Transaction = z.infer<typeof transactionSchema>;

export const transactionPageSchema = laravelPageSchema(transactionSchema);

export type TransactionPage = z.infer<typeof transactionPageSchema>;

export const spendLimitBodySchema = z
  .object({
    amount: moneyInputSchema.nullable(),
    reset: resetScheduleSchema.nullable(),
  })
  .strict();

export const autoRechargeBodySchema = z
  .object({
    enabled: z.boolean(),
    amount: moneyInputSchema.nullable(),
    threshold: moneyInputSchema.nullable(),
    consent_version: z.string().min(1),
  })
  .strict();

export const topupBodySchema = z
  .object({
    credit_amount: moneyInputSchema,
    quote_version: z.string().min(1),
    consent_version: z.string().nullish(),
  })
  .strict();

export const topupQuoteBodySchema = z
  .object({
    credit_amount: moneyInputSchema,
  })
  .strict();
