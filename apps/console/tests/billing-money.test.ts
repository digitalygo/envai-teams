import { describe, expect, it } from 'vitest';
import {
  formatMoney,
  isAtLeast,
  isCentsPrecision,
  isMoneyAmount,
  isMoneyInput,
  isStrictlyBelow,
  moneyCompare,
  moneyInputFromAmount,
  normalizeMoney,
  parseMoneyInput,
  zeroMoney,
} from '@/lib/billing/money';

describe('money input parsing', () => {
  it('accepts plain and fractional decimal input', () => {
    expect(isMoneyInput('100')).toBe(true);
    expect(isMoneyInput('100.00')).toBe(true);
    expect(isMoneyInput('0.003')).toBe(true);
    expect(isMoneyInput('0.000000000001')).toBe(true);
    expect(isMoneyInput('-0.003')).toBe(true);
    expect(isMoneyInput('0')).toBe(true);
  });

  it('rejects float notation, grouping separators and excess precision', () => {
    expect(isMoneyInput('1e-3')).toBe(false);
    expect(isMoneyInput('1.005.00')).toBe(false);
    expect(isMoneyInput('01.00')).toBe(false);
    expect(isMoneyInput('0.0000000000001')).toBe(false);
    expect(isMoneyInput('')).toBe(false);
  });

  it('normalizes inputs to twelve fractional digits without float math', () => {
    expect(normalizeMoney('100')).toBe('100.000000000000');
    expect(normalizeMoney('0.003')).toBe('0.003000000000');
    expect(normalizeMoney('105.500000000000')).toBe('105.500000000000');
    expect(normalizeMoney('-0.003')).toBe('-0.003000000000');
    expect(normalizeMoney('0.0000000000001')).toBeNull();
    expect(normalizeMoney('1e-3')).toBeNull();
  });

  it('parses localized input with comma separators and spacing', () => {
    expect(parseMoneyInput(' 100,50 ')).toBe('100.500000000000');
    expect(parseMoneyInput('0,003')).toBe('0.003000000000');
    expect(parseMoneyInput('1 000')).toBeNull();
    expect(parseMoneyInput('1 0')).toBeNull();
    expect(parseMoneyInput('abc')).toBeNull();
  });

  it('round trips amounts back to plain user input', () => {
    expect(moneyInputFromAmount('50.000000000000')).toBe('50');
    expect(moneyInputFromAmount('0.003000000000')).toBe('0.003');
    expect(moneyInputFromAmount('-0.500000000000')).toBe('-0.5');
  });

  it('keeps the twelve digit amount form distinct from free input', () => {
    expect(isMoneyAmount('100.000000000000')).toBe(true);
    expect(isMoneyAmount('100.00')).toBe(true);
    expect(isMoneyAmount('100')).toBe(false);
    expect(isMoneyAmount('1e-3')).toBe(false);
  });
});

describe('money cents precision', () => {
  it('accepts at most two fractional digits for top-up amounts', () => {
    expect(isCentsPrecision('100')).toBe(true);
    expect(isCentsPrecision('100.5')).toBe(true);
    expect(isCentsPrecision('100,50')).toBe(true);
    expect(isCentsPrecision('0.00')).toBe(true);
  });

  it('rejects sub-cent precision for top-up amounts', () => {
    expect(isCentsPrecision('0.003')).toBe(false);
    expect(isCentsPrecision('100.005')).toBe(false);
    expect(isCentsPrecision('1 0')).toBe(false);
    expect(isCentsPrecision('abc')).toBe(false);
  });
});

describe('money comparison', () => {
  it('compares exact twelve digit amounts with bigint units', () => {
    expect(moneyCompare('0.003000000000', '0.003000000000')).toBe(0);
    expect(moneyCompare('0.002000000000', '0.003000000000')).toBe(-1);
    expect(moneyCompare('123456789012.999999999999', '123456789012.999999999998')).toBe(1);
    expect(moneyCompare('-0.003000000000', '0.000000000000')).toBe(-1);
  });

  it('throws on invalid amounts instead of guessing', () => {
    expect(() => moneyCompare('1e-3', '0.000000000000')).toThrow();
  });

  it('keeps minimum and threshold checks strict where required', () => {
    expect(isAtLeast('10.000000000000', '10.000000000000')).toBe(true);
    expect(isAtLeast('9.999999999999', '10.000000000000')).toBe(false);
    expect(isStrictlyBelow('5.000000000000', '5.000000000000')).toBe(false);
    expect(isStrictlyBelow('4.999999999999', '5.000000000000')).toBe(true);
    expect(zeroMoney).toBe('0.000000000000');
  });
});

describe('money display', () => {
  it('formats tiny sub-cent amounts meaningfully instead of zero', () => {
    expect(formatMoney('0.003000000000')).toBe('0,003 €');
    expect(formatMoney('0.000000000001')).toBe('0,000000000001 €');
    expect(formatMoney('-0.003000000000')).toBe('-0,003 €');
  });

  it('formats ordinary and large amounts with italian grouping', () => {
    expect(formatMoney('105.500000000000')).toBe('105,50 €');
    expect(formatMoney('1234567.890000000000')).toBe('1.234.567,89 €');
    expect(formatMoney(zeroMoney)).toBe('0,00 €');
    expect(formatMoney(null)).toBe('—');
    expect(formatMoney('not-money')).toBe('not-money');
  });
});
