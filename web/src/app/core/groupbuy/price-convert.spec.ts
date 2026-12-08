import { describe, expect, it } from 'vitest';
import { convertPrice } from './price-convert';

describe('convertPrice (A-2)', () => {
  it.each([
    ['100', '0.29', 'floor', 0, 29n],
    ['100', '0.07', 'ceil', 0, 7n],
    ['100', '0.57', 'floor', 0, 57n],
    ['50', '0.14', 'ceil', 0, 7n],
    ['1458', '0.26', 'ceil', 1, 380n],
    ['1458', '0.26', 'round', 1, 380n],
    ['1458', '0.26', 'floor', 1, 370n],
    ['1000', '0.26', 'ceil', 0, 260n],
    ['1000', '0.215', 'ceil', 2, 300n],
    ['0.5', '1', 'round', 0, 1n],
    ['0.49', '1', 'round', 0, 0n],
    ['10.25', '0.123456', 'floor', 0, 1n],
  ] as const)('%s x %s %s d%i = %s', (price, rate, mode, digits, expected) => {
    expect(convertPrice(price, rate, mode, digits)).toBe(expected);
  });

  it.each([['1,458'], ['1e3'], [''], ['.5'], ['-1'], [' 1'], ['1.234'], ['12345678901']])(
    'rejects price %j',
    (price) => {
      expect(convertPrice(price, '0.26', 'ceil', 0)).toBeNull();
    },
  );

  it.each([['0'], ['0.000000'], [''], ['.5'], ['1e3'], ['1,5'], ['0.1234567'], ['1234567']])(
    'rejects rate %j',
    (rate) => {
      expect(convertPrice('100', rate, 'ceil', 0)).toBeNull();
    },
  );
});
