const moneyInputPattern = /^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/;
const moneyAmountPattern = /^-?[0-9]+\.[0-9]{1,12}$/;
const splitAmountPattern = /^(-)?([0-9]+)(?:\.([0-9]+))?$/;

export const zeroMoney = '0.000000000000';
export const fractionDigits = 12;

export function isMoneyInput(value: string): boolean {
  return moneyInputPattern.test(value);
}

export function isMoneyAmount(value: string): boolean {
  return moneyAmountPattern.test(value);
}

export function normalizeMoney(value: string): string | null {
  const match = splitAmountPattern.exec(value);
  if (match === null) {
    return null;
  }
  const sign = match[1] ?? '';
  const integerPart = match[2] ?? '';
  const fractionPart = match[3] ?? '';
  if (fractionPart.length > fractionDigits) {
    return null;
  }
  return `${sign}${integerPart}.${fractionPart.padEnd(fractionDigits, '0')}`;
}

export function parseMoneyInput(raw: string): string | null {
  const trimmedInput = raw.trim();
  if (/\s/.test(trimmedInput)) {
    return null;
  }
  const normalizedInput = trimmedInput.replace(',', '.');
  if (!isMoneyInput(normalizedInput)) {
    return null;
  }
  return normalizeMoney(normalizedInput);
}

export function moneyInputFromAmount(amount: string): string {
  const normalized = normalizeMoney(amount);
  if (normalized === null) {
    return amount;
  }
  const negative = normalized.startsWith('-');
  const digits = normalized.slice(negative ? 1 : 0);
  const integerPart = digits.slice(0, digits.length - fractionDigits - 1);
  const fractionPart = digits.slice(digits.length - fractionDigits).replace(/0+$/, '');
  const plain = fractionPart === '' ? integerPart : `${integerPart}.${fractionPart}`;
  return negative ? `-${plain}` : plain;
}

function unitsOf(normalized: string): bigint {
  const negative = normalized.startsWith('-');
  const digits = normalized.replace('-', '').replace('.', '');
  const units = BigInt(digits);
  return negative ? -units : units;
}

export function moneyCompare(left: string, right: string): number {
  const normalizedLeft = normalizeMoney(left);
  const normalizedRight = normalizeMoney(right);
  if (normalizedLeft === null || normalizedRight === null) {
    throw new Error('invalid money amount');
  }
  const leftUnits = unitsOf(normalizedLeft);
  const rightUnits = unitsOf(normalizedRight);
  if (leftUnits < rightUnits) {
    return -1;
  }
  if (leftUnits > rightUnits) {
    return 1;
  }
  return 0;
}

export function isAtLeast(value: string, minimum: string): boolean {
  return moneyCompare(value, minimum) >= 0;
}

export function isStrictlyBelow(value: string, threshold: string): boolean {
  return moneyCompare(value, threshold) < 0;
}

export function isCentsPrecision(value: string): boolean {
  const trimmedValue = value.trim();
  if (/\s/.test(trimmedValue)) {
    return false;
  }
  const normalizedInput = trimmedValue.replace(',', '.');
  if (!isMoneyInput(normalizedInput)) {
    return false;
  }
  const fractionPart = normalizedInput.includes('.') ? (normalizedInput.split('.')[1] ?? '') : '';
  return fractionPart.length <= 2;
}

export function formatMoney(value: string | null): string {
  if (value === null) {
    return '—';
  }
  const normalized = normalizeMoney(value);
  if (normalized === null) {
    return value;
  }
  const negative = normalized.startsWith('-');
  const digits = normalized.slice(negative ? 1 : 0);
  const integerPart = digits.slice(0, digits.length - fractionDigits - 1);
  const rawFraction = digits.slice(digits.length - fractionDigits);
  const trimmedFraction = rawFraction.replace(/0+$/, '');
  const fractionPart = trimmedFraction.padEnd(2, '0');
  const groupedInteger = integerPart.replace(/\B(?=(\d{3})+(?!\d))/g, '.');
  const sign = negative ? '-' : '';
  return `${sign}${groupedInteger},${fractionPart} €`;
}
