import { moneyInputFromAmount } from '@/lib/billing/money';
import type { RecentCall } from '@/lib/overview/schemas';

export function formatCallMoney(amount: RecentCall['cost'] | undefined): string | null {
  if (!amount || !['EUR', 'USD'].includes(amount.currency)) return null;
  return `${moneyInputFromAmount(amount.amount).replace('.', ',')} €`;
}
