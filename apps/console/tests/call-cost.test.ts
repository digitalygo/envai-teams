import { describe, expect, it } from 'vitest';
import { formatCallMoney } from '@/lib/calls/cost';

describe('EUR-only call cost projection', () => {
  it('uses the existing numeric parity convention and retains verified zero', () => {
    expect(formatCallMoney({ currency: 'USD', amount: '0.000000000001' })).toBe('0,000000000001 €');
    expect(formatCallMoney({ currency: 'EUR', amount: '0' })).toBe('0 €');
    expect(formatCallMoney({ currency: 'USD', amount: '0' })).toBe('0 €');
  });

  it('does not turn unsupported currency or missing evidence into a debit or zero', () => {
    expect(formatCallMoney({ currency: 'GBP', amount: '1' })).toBeNull();
    expect(formatCallMoney(null)).toBeNull();
  });
});
