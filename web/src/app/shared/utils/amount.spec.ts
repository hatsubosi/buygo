import { MAX_AMOUNT, isAboveZero, parseAmount, parsePrice, parseRate } from './amount';

describe('parseAmount, whole amounts', () => {
  const cases: [string, bigint | null][] = [
    ['1000', 1000n],
    [' 1000 ', 1000n],
    ['007', 7n],
    ['0', 0n],
    ['1,000', 1000n],
    ['１０００', 1000n],
    ['１，０００', 1000n],
    ['1，000', 1000n],
    // Commas between digits are accepted as the quantity rule does; the size of a group is not checked.
    ['1,0,0', 100n],
    ['1,,0', null],
    [',5', null],
    ['5,', null],
    [',', null],
    ['1.5', null],
    ['１．５', null],
    ['1e3', null],
    ['12abc', null],
    ['1 000', null],
    ['-5', null],
    ['－５', null],
    ['+5', null],
    ['', null],
    ['   ', null],
    // Beyond 2^53 the value stays exact.
    ['9007199254740993', 9007199254740993n],
    ['123,456,789,012,345,678,901', 123456789012345678901n],
  ];
  for (const [typed, expected] of cases) {
    it(`reads ${JSON.stringify(typed)} as ${expected === null ? 'not a number' : expected}`, () => {
      expect(parseAmount(typed)).toBe(expected);
    });
  }
});

describe('parseAmount, whole amounts with a sign', () => {
  const cases: [string, bigint | null][] = [
    ['-50', -50n],
    ['－５０', -50n],
    ['-1,000', -1000n],
    ['50', 50n],
    ['-0', 0n],
    ['--5', null],
    ['- 5', null],
    ['5-', null],
    ['-', null],
    ['-,5', null],
    ['-1.5', null],
    ['-9007199254740993', -9007199254740993n],
  ];
  for (const [typed, expected] of cases) {
    it(`reads ${JSON.stringify(typed)} as ${expected === null ? 'not a number' : expected}`, () => {
      expect(parseAmount(typed, { allowNegative: true })).toBe(expected);
    });
  }
});

describe('parseAmount, decimal amounts', () => {
  const cases: [string, string | null][] = [
    ['12.5', '12.5'],
    ['12.50', '12.50'],
    ['12', '12'],
    ['007.5', '007.5'],
    [' 1,234.56 ', '1234.56'],
    ['１２．５', '12.5'],
    ['１，２３４．５６', '1234.56'],
    ['12.345', null],
    ['12.', null],
    ['.5', null],
    ['1.2.3', null],
    ['1,2.5', '12.5'],
    ['1,,2.5', null],
    ['1.2,5', null],
    ['1e3', null],
    ['-5', null],
    ['', null],
    ['12abc', null],
    // A decimal stays a string, so nothing is lost to floating point.
    ['9007199254740993.25', '9007199254740993.25'],
  ];
  for (const [typed, expected] of cases) {
    it(`reads ${JSON.stringify(typed)} as ${expected === null ? 'not a number' : expected} (2 decimals)`, () => {
      expect(parseAmount(typed, { maxDecimals: 2 })).toBe(expected);
    });
  }

  it('reads a sign only when asked, full-width too', () => {
    expect(parseAmount('-5.5', { maxDecimals: 2 })).toBeNull();
    expect(parseAmount('-5.5', { maxDecimals: 2, allowNegative: true })).toBe('-5.5');
    expect(parseAmount('－５．５', { maxDecimals: 2, allowNegative: true })).toBe('-5.5');
  });

  it('allows as many decimals as asked for', () => {
    expect(parseAmount('1.123456', { maxDecimals: 6 })).toBe('1.123456');
    expect(parseAmount('1.1234567', { maxDecimals: 6 })).toBeNull();
  });
});

it('has the largest amount the API takes', () => {
  expect(MAX_AMOUNT).toBe(1_000_000_000n);
});

describe('parsePrice, parseRate and isAboveZero', () => {
  it.each([
    ['1,234.50', '1234.50'],
    ['１２３４．５０', '1234.50'],
    ['0', '0'],
    ['9,999,999,999.99', '9999999999.99'],
    ['0000000001', '0000000001'],
  ])('reads the price %j as %j', (typed, out) => {
    expect(parsePrice(typed)).toBe(out);
  });

  it.each(['', ' ', 'abc', '1e3', '+1', '-1', '1.234', '12345678901', '1,,2', '.5', '5.'])(
    'refuses the price %j',
    (typed) => expect(parsePrice(typed)).toBeNull(),
  );

  it.each([
    ['１２３４．５', '1234.5'],
    ['１２３．４５６７８９', '123.456789'],
    ['0.000001', '0.000001'],
    ['999999.999999', '999999.999999'],
    ['0', '0'],
  ])('reads the rate %j as %j', (typed, out) => {
    expect(parseRate(typed)).toBe(out);
  });

  it.each([
    '',
    'abc',
    '1e3',
    '+1',
    '-1',
    '1.1234567',
    '1234567',
    '.5',
    '1,234.5',
    '1,5',
    '0,215',
    '１２３，４５６',
    '1，5',
    '1,234,567',
  ])('refuses the rate %j', (typed) => expect(parseRate(typed)).toBeNull());

  it('tells zero from above zero by its digits, not by a number', () => {
    for (const z of ['0', '0.000000', '000']) expect(isAboveZero(z), z).toBe(false);
    for (const p of ['0.000001', '1', '999999.999999']) expect(isAboveZero(p), p).toBe(true);
  });
});
