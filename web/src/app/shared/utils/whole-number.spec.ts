import { parseWholeNumber } from './whole-number';

describe('parseWholeNumber', () => {
  const cases: [string, number | null][] = [
    ['12', 12],
    [' 12 ', 12],
    ['007', 7],
    ['0', 0],
    ['1,000', 1000],
    ['1,000,000', 1_000_000],
    ['１０', 10],
    ['１，０００', 1000],
    ['1，000', 1000],
    ['1.5', null],
    ['1e3', null],
    ['-3', null],
    ['+3', null],
    ['12abc', null],
    ['1 000', null],
    ['', null],
    ['   ', null],
    [',', null],
    [',1', null],
    ['1,', null],
    ['1,,000', null],
  ];

  for (const [typed, expected] of cases) {
    it(`reads ${JSON.stringify(typed)} as ${expected === null ? 'not a number' : expected}`, () => {
      expect(parseWholeNumber(typed)).toBe(expected);
    });
  }

  it('stops at the largest safe integer for an absurdly long number', () => {
    expect(parseWholeNumber('9'.repeat(40))).toBe(Number.MAX_SAFE_INTEGER);
  });
});
