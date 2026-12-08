import { describe, expect, it } from 'vitest';
import { formatPrice, formatTwd, groupDigits } from './money-format';

describe('money format', () => {
  it('formats prices with symbols or the currency code', () => {
    expect(groupDigits('1234567')).toBe('1,234,567');
    expect(formatPrice('JPY', '1490')).toBe('¥1,490');
    expect(formatPrice('USD', '1234567.5')).toBe('US$1,234,567.5');
    expect(formatPrice('EUR', '12.30')).toBe('EUR 12.30');
    expect(formatPrice('JPY', '')).toBe('');
    expect(formatTwd(12800n)).toBe('NT$12,800');
  });
});
