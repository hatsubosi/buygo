import { describe, expect, it } from 'vitest';

import { averageFill, pasteFill, sumCheck } from './bundle-fill';

const ones = (n: number) => Array.from({ length: n }, () => 1);

describe('averageFill (全部平均)', () => {
  it('gives the remainder to the first piece that comes once', () => {
    const prices = averageFill('10000', 'JPY', ones(12));
    expect(prices).toEqual(['837', ...Array.from({ length: 11 }, () => '833')]);
  });

  it('skips a piece that comes several times while another comes once', () => {
    // 2 + 1 + 1 = 4 pieces: 1002 = 250 × 4 + 2.
    expect(averageFill('1002', 'JPY', [2, 1, 1])).toEqual(['250', '252', '250']);
  });

  it('splits the remainder over the first piece whose count divides it', () => {
    // 2 + 3 = 5 pieces: 1004 = 200 × 5 + 4, which 2 divides.
    expect(averageFill('1004', 'JPY', [2, 3])).toEqual(['202', '200']);
    expect(averageFill('1003', 'JPY', [2, 3])).toEqual(['200', '201']);
  });

  it('leaves the average where no piece can hold the remainder', () => {
    expect(averageFill('1001', 'JPY', [3, 3])).toEqual(['166', '166']);
  });

  it("rounds down to the currency's decimals", () => {
    expect(averageFill('100', 'USD', [1, 1, 1])).toEqual(['33.34', '33.33', '33.33']);
    expect(averageFill('100', 'JPY', [1, 1, 1])).toEqual(['34', '33', '33']);
  });

  it('keeps the decimals typed in the price of a bundle', () => {
    expect(averageFill('100.5', 'JPY', [1, 1])).toEqual(['50.5', '50']);
  });

  it('reads the price like the field does, and says nothing for one it cannot read', () => {
    expect(averageFill('１，０００', 'JPY', [1, 1])).toEqual(['500', '500']);
    expect(averageFill('', 'JPY', [1])).toBeNull();
    expect(averageFill('100', 'JPY', [])).toBeNull();
    expect(averageFill('100', 'JPY', [0])).toBeNull();
  });
});

describe('pasteFill (貼上一串數字)', () => {
  const fill = (text: string, count: number) => pasteFill(text, count);

  it('splits on spaces, tabs and new lines, a comma then being thousands', () => {
    expect(fill('1,200 900', 2)).toEqual({ prices: ['1200', '900'] });
    expect(fill('1,200\n900\t50', 3)).toEqual({ prices: ['1200', '900', '50'] });
  });

  it('splits on commas when there is no space', () => {
    expect(fill('1000,1200', 2)).toEqual({ prices: ['1000', '1200'] });
  });

  it('turns full-width digits, commas and spaces into ASCII first', () => {
    expect(fill('１０００　１，２００', 2)).toEqual({ prices: ['1000', '1200'] });
  });

  it('fills nothing when a comma could be either thing', () => {
    const error = '看不出逗號是分隔還是千分位，請用空白或換行分開';
    expect(fill('1,200', 1)).toEqual({ error });
    expect(fill('100,200,300', 3)).toEqual({ error });
    expect(fill('１，２００', 2)).toEqual({ error });
  });

  it('fills nothing when the counts differ', () => {
    expect(fill('1 2 3 4 5 6 7 8 9 10 11', 12)).toEqual({
      error: '貼了 11 個數字，子項目有 12 個',
    });
  });

  it('names the place of what is not a number', () => {
    expect(fill('100 abc 300', 3)).toEqual({ error: '第 2 個不是數字' });
    expect(fill('100,200,', 3)).toEqual({ error: '第 3 個不是數字' });
    expect(fill('', 3)).toEqual({ error: '請先貼上數字' });
  });
});

describe('sumCheck (子項目合計)', () => {
  const pieces = (...list: [string, number][]) =>
    list.map(([price, quantity]) => ({ price, quantity }));

  it('is equal only to the last yen', () => {
    expect(sumCheck('12000', 'JPY', pieces(['1000', 12]))).toEqual({
      equal: true,
      text: '子項目合計 ¥12,000 ＝ 一套 ¥12,000',
    });
    expect(sumCheck('12000', 'JPY', pieces(['11999', 1])).equal).toBe(false);
    expect(sumCheck('12000', 'JPY', pieces(['12001', 1])).equal).toBe(false);
  });

  it('says what is missing or over', () => {
    expect(sumCheck('12000', 'JPY', pieces(['11900', 1])).text).toBe(
      '子項目合計 ¥11,900，還差 ¥100',
    );
    expect(sumCheck('12000', 'JPY', pieces(['12100', 1])).text).toBe(
      '子項目合計 ¥12,100，多了 ¥100',
    );
  });

  it('adds decimals exactly', () => {
    expect(sumCheck('0.3', 'USD', pieces(['0.1', 1], ['0.2', 1])).equal).toBe(true);
  });

  it('is not equal while a price or a count is missing', () => {
    expect(sumCheck('100', 'JPY', pieces(['', 1])).equal).toBe(false);
    expect(sumCheck('100', 'JPY', pieces(['100', 0])).equal).toBe(false);
    expect(sumCheck('', 'JPY', pieces(['100', 1])).equal).toBe(false);
  });
});
