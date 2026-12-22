import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  RateRoundingTemplateSchema,
  RoundingMethod,
  SpecTemplateSchema,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  blankRateValue,
  blankSpecValue,
  MAX_ROUNDING_DIGIT,
  NAME_MAX,
  parseSpecNames,
  ratePayload,
  rateErrors,
  type RateValue,
  rateValueOf,
  SPEC_NAME_MAX,
  specErrors,
  specPayload,
  specValueOf,
} from './template-view';

const good: RateValue = {
  name: '日本代購',
  sourceCurrency: 'JPY',
  exchangeRate: '0.215',
  method: RoundingMethod.CEIL,
  digit: 0,
};
const rate = (over: Partial<RateValue>) => rateErrors({ ...good, ...over });

describe('limits are the backend ones', () => {
  it('names and spec names are 50 characters, the digit goes to 4', () => {
    expect(NAME_MAX).toBe(50);
    expect(SPEC_NAME_MAX).toBe(50);
    expect(MAX_ROUNDING_DIGIT).toBe(4);
  });
});

describe('rateErrors: name', () => {
  it('is required after trimming', () => {
    expect(rate({ name: '' }).name).toBeTruthy();
    expect(rate({ name: ' 　\t ' }).name).toBeTruthy();
    expect(rate({ name: ' 日本 ' }).name).toBeUndefined();
  });

  it('allows 50 characters and refuses 51, in Chinese text', () => {
    expect(rate({ name: '代'.repeat(50) }).name).toBeUndefined();
    expect(rate({ name: '代'.repeat(51) }).name).toContain('50');
  });

  it('counts an emoji as one character, as the backend counts code points', () => {
    expect(rate({ name: '😀'.repeat(50) }).name).toBeUndefined();
    expect(rate({ name: '😀'.repeat(51) }).name).toBeTruthy();
  });

  it('counts the trimmed name, which is what is sent', () => {
    expect(rate({ name: `  ${'a'.repeat(50)}  ` }).name).toBeUndefined();
  });
});

describe('rateErrors: currency', () => {
  it.each(['JPY', 'KRW', 'TWD', 'ZZZ'])('accepts %s', (c) => {
    expect(rate({ sourceCurrency: c }).sourceCurrency).toBeUndefined();
  });

  it.each(['', 'jpy', 'Jpy', 'JP', 'JPYY', 'J1Y', 'J Y', '日圓', 'JPÝ'])('refuses %j', (c) => {
    expect(rate({ sourceCurrency: c }).sourceCurrency).toBeTruthy();
  });

  it('ignores spaces around it', () => {
    expect(rate({ sourceCurrency: ' JPY ' }).sourceCurrency).toBeUndefined();
  });
});

describe('rateErrors: exchange rate (up to 6 integer and 6 decimal digits, above 0)', () => {
  it.each([
    '0.215',
    '1',
    '0.000001',
    '999999',
    '999999.999999',
    '123456.123456',
    '0.2150',
    '007',
    '１２３',
    '０．２１５',
  ])('accepts %j', (r) => {
    expect(rate({ exchangeRate: r }).exchangeRate).toBeUndefined();
  });

  it.each([
    '',
    ' ',
    '0',
    '0.0',
    '0.000000',
    '1234567',
    '1.1234567',
    '.5',
    '5.',
    '-1',
    '+1',
    '1e3',
    '0x10',
    'abc',
    '1,5',
    '0,215',
    '1,234.5',
    '１２３，４５６',
    '１，２３４，５６７',
    '１ ２',
    '1,,5',
    '1.2.3',
    '+１',
    '1 2',
    'NaN',
    'Infinity',
  ])('refuses %j', (r) => {
    expect(rate({ exchangeRate: r }).exchangeRate).toBeTruthy();
  });

  it('is not read as a JS number: a rate that a double cannot hold still passes', () => {
    expect(rate({ exchangeRate: '999999.999999' }).exchangeRate).toBeUndefined();
    expect(rate({ exchangeRate: '0.000001' }).exchangeRate).toBeUndefined();
  });
});

describe('rateErrors: rounding', () => {
  it('needs a method', () => {
    expect(rate({ method: RoundingMethod.UNSPECIFIED }).method).toBeTruthy();
    for (const m of [RoundingMethod.CEIL, RoundingMethod.ROUND, RoundingMethod.FLOOR]) {
      expect(rate({ method: m }).method).toBeUndefined();
    }
  });

  it('takes the digit from 0 to 4', () => {
    for (const d of [0, 1, 2, 3, 4]) expect(rate({ digit: d }).digit).toBeUndefined();
    for (const d of [-1, 5, 1.5, Number.NaN, 100]) expect(rate({ digit: d }).digit).toBeTruthy();
  });

  it('has no errors for a good value', () => {
    expect(rateErrors(good)).toEqual({});
  });
});

describe('ratePayload reads the rate like every amount field', () => {
  it.each([
    ['１２３４．５', '1234.5'],
    ['１２３．４５', '123.45'],
    [' ０．２１ ', '0.21'],
  ])('sends %j as %j', (typed, sent) => {
    expect(ratePayload({ ...good, exchangeRate: typed }).exchangeRate).toBe(sent);
  });
});

describe('ratePayload', () => {
  it('trims the name, the currency and the rate, and keeps the rate as the typed string', () => {
    const p = ratePayload({
      ...good,
      name: '  日本代購  ',
      sourceCurrency: ' JPY ',
      exchangeRate: ' 0.2150 ',
      method: RoundingMethod.ROUND,
      digit: 2,
    });
    expect(p).toEqual({
      name: '日本代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.2150',
      rounding: { method: RoundingMethod.ROUND, digit: 2 },
    });
    expect(typeof p.exchangeRate).toBe('string');
  });
});

describe('rate form values', () => {
  it('starts as JPY, 無條件進位, 個位', () => {
    expect(blankRateValue()).toEqual({
      name: '',
      sourceCurrency: 'JPY',
      exchangeRate: '',
      method: RoundingMethod.CEIL,
      digit: 0,
    });
  });

  it('is filled from a template for editing', () => {
    const t = create(RateRoundingTemplateSchema, {
      id: 'r1',
      name: '韓國代購',
      sourceCurrency: 'KRW',
      exchangeRate: '0.0270',
      rounding: { method: RoundingMethod.ROUND, digit: 1 },
    });
    expect(rateValueOf(t)).toEqual({
      name: '韓國代購',
      sourceCurrency: 'KRW',
      exchangeRate: '0.0270',
      method: RoundingMethod.ROUND,
      digit: 1,
    });
  });

  it('falls back to the blank rounding for a template without one', () => {
    const t = create(RateRoundingTemplateSchema, { id: 'r1', name: 'x' });
    expect(rateValueOf(t)).toMatchObject({ method: RoundingMethod.CEIL, digit: 0 });
  });
});

describe('parseSpecNames', () => {
  it('trims each line, drops blank ones and keeps the order', () => {
    expect(parseSpecNames('XL\n  M \n\n   \nS\r\n　L　\n')).toEqual(['XL', 'M', 'S', 'L']);
  });

  it('is empty for an empty or blank text', () => {
    expect(parseSpecNames('')).toEqual([]);
    expect(parseSpecNames(' \n \n')).toEqual([]);
  });
});

const spec = (name: string, specNames: string) => specErrors({ name, specNames });

describe('specErrors', () => {
  it('needs a name within 50 characters, as a rate template does', () => {
    expect(spec('', 'S').name).toBeTruthy();
    expect(spec('   ', 'S').name).toBeTruthy();
    expect(spec('尺'.repeat(50), 'S').name).toBeUndefined();
    expect(spec('尺'.repeat(51), 'S').name).toBeTruthy();
    expect(spec('😀'.repeat(50), 'S').name).toBeUndefined();
    expect(spec('😀'.repeat(51), 'S').name).toBeTruthy();
  });

  it('needs at least one spec name; blank lines do not count', () => {
    expect(spec('a', '').specNames).toBeTruthy();
    expect(spec('a', '\n  \n　').specNames).toBeTruthy();
    expect(spec('a', 'S').specNames).toBeUndefined();
  });

  it('allows a spec name of 50 characters and refuses 51, in Chinese and emoji', () => {
    expect(spec('a', '藍'.repeat(50)).specNames).toBeUndefined();
    expect(spec('a', '藍'.repeat(51)).specNames).toBeTruthy();
    expect(spec('a', '😀'.repeat(50)).specNames).toBeUndefined();
    expect(spec('a', `S\n${'😀'.repeat(51)}`).specNames).toBeTruthy();
  });

  it('counts a line after trimming it', () => {
    expect(spec('a', `  ${'x'.repeat(50)}  `).specNames).toBeUndefined();
  });

  it('refuses a name repeated after trimming and names it', () => {
    const e = spec('a', 'S\nM\n  S ').specNames;
    expect(e).toContain('S');
    expect(spec('a', '黑色\n 黑色').specNames).toContain('黑色');
  });

  it('names the first repeat when there are several', () => {
    const e = spec('a', 'A\nB\nB\nA').specNames;
    expect(e).toContain('B');
  });

  it('does not count a different case or a blank line between as a repeat', () => {
    expect(spec('a', 's\nS').specNames).toBeUndefined();
    expect(spec('a', 'S\n\n\nM').specNames).toBeUndefined();
  });

  it('has no errors for a good value', () => {
    expect(spec('衣服尺寸', 'S\nM\nL')).toEqual({});
  });
});

describe('spec form values and payload', () => {
  it('starts empty', () => {
    expect(blankSpecValue()).toEqual({ name: '', specNames: '' });
  });

  it('is filled from a template, one name per line in order', () => {
    const t = create(SpecTemplateSchema, { id: 's1', name: '尺寸', specNames: ['XL', 'S', 'M'] });
    expect(specValueOf(t)).toEqual({ name: '尺寸', specNames: 'XL\nS\nM' });
  });

  it('sends the trimmed name and the trimmed names in the typed order', () => {
    expect(specPayload({ name: ' 尺寸 ', specNames: ' XL\n\nS \n M' })).toEqual({
      name: '尺寸',
      specNames: ['XL', 'S', 'M'],
    });
  });
});
