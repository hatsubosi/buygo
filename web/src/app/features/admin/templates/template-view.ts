import {
  type RateRoundingTemplate,
  RoundingMethod,
  type SpecTemplate,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { RateTemplateWrite, SpecTemplateWrite } from '../../../core/groupbuy/groupbuy.service';
import { isAboveZero, parseRate } from '../../../shared/utils/amount';
import { codePoints } from '../announcements/announcement-view';

/**
 * The backend's limits (service/groupbuy_template.go and groupbuy_product.go:
 * maxTemplateNameRunes, maxSpecNameRunes, maxRoundingDigit), counted in code
 * points, so an emoji is one.
 */
export const NAME_MAX = 50;
export const SPEC_NAME_MAX = 50;
export const MAX_ROUNDING_DIGIT = 4;

/** money.CheckCurrency: three upper-case letters, not upper-cased for the caller. */
const CURRENCY_PATTERN = /^[A-Z]{3}$/;

const ROUNDING_METHODS_ALLOWED: readonly RoundingMethod[] = [
  RoundingMethod.CEIL,
  RoundingMethod.ROUND,
  RoundingMethod.FLOOR,
];

function nameError(name: string): string | undefined {
  const n = name.trim();
  if (n === '') return '請填寫名稱';
  if (codePoints(n) > NAME_MAX) return `名稱最多 ${NAME_MAX} 字`;
  return undefined;
}

// ---------- 匯率進位模板 ----------

/** What the rate form holds: the rate is the text as typed. */
export interface RateValue {
  name: string;
  sourceCurrency: string;
  exchangeRate: string;
  method: RoundingMethod;
  digit: number;
}

export type RateField = 'name' | 'sourceCurrency' | 'exchangeRate' | 'method' | 'digit';

/** The fields in the order they sit on the form (the first wrong one gets the focus). */
export const RATE_FIELD_ORDER: readonly RateField[] = [
  'name',
  'sourceCurrency',
  'exchangeRate',
  'method',
  'digit',
];

export function blankRateValue(): RateValue {
  return {
    name: '',
    sourceCurrency: 'JPY',
    exchangeRate: '',
    method: RoundingMethod.CEIL,
    digit: 0,
  };
}

export function rateValueOf(t: RateRoundingTemplate): RateValue {
  return {
    name: t.name,
    sourceCurrency: t.sourceCurrency,
    exchangeRate: t.exchangeRate,
    method: t.rounding?.method || RoundingMethod.CEIL,
    digit: t.rounding?.digit ?? 0,
  };
}

/** The message of each wrong field; none for a good value. */
export function rateErrors(v: RateValue): Partial<Record<RateField, string>> {
  const errors: Partial<Record<RateField, string>> = {};
  const name = nameError(v.name);
  if (name) errors.name = name;
  if (!CURRENCY_PATTERN.test(v.sourceCurrency.trim())) {
    errors.sourceCurrency = '請填三個大寫英文字母，例如 JPY';
  }
  const rate = v.exchangeRate.trim();
  if (rate === '') errors.exchangeRate = '請填寫匯率';
  else {
    const parsed = parseRate(rate);
    if (parsed === null) errors.exchangeRate = '匯率要是數字，整數最多 6 位、小數最多 6 位';
    else if (!isAboveZero(parsed)) errors.exchangeRate = '匯率要大於 0';
  }
  if (!ROUNDING_METHODS_ALLOWED.includes(v.method)) errors.method = '請選擇進位方式';
  if (!Number.isInteger(v.digit) || v.digit < 0 || v.digit > MAX_ROUNDING_DIGIT) {
    errors.digit = `進位位數要在 0 到 ${MAX_ROUNDING_DIGIT} 之間`;
  }
  return errors;
}

/** The request for a value with no errors. The rate goes as the typed string, never as a number. */
export function ratePayload(v: RateValue): RateTemplateWrite {
  return {
    name: v.name.trim(),
    sourceCurrency: v.sourceCurrency.trim(),
    exchangeRate: parseRate(v.exchangeRate) ?? v.exchangeRate.trim(),
    rounding: { method: v.method, digit: v.digit },
  };
}

// ---------- 規格模板 ----------

/** What the spec form holds: the spec names are the textarea's text, one per line. */
export interface SpecValue {
  name: string;
  specNames: string;
}

export type SpecField = 'name' | 'specNames';

export const SPEC_FIELD_ORDER: readonly SpecField[] = ['name', 'specNames'];

export function blankSpecValue(): SpecValue {
  return { name: '', specNames: '' };
}

export function specValueOf(t: SpecTemplate): SpecValue {
  return { name: t.name, specNames: t.specNames.join('\n') };
}

/** One name per line: each trimmed, blank lines dropped, the order kept. */
export function parseSpecNames(text: string): string[] {
  return text
    .split(/\r\n|\r|\n/)
    .map((line) => line.trim())
    .filter((line) => line !== '');
}

/** A name for a message: long ones are cut so the sentence stays one line. */
function shorten(name: string): string {
  const chars = [...name];
  return chars.length > 12 ? `${chars.slice(0, 12).join('')}…` : name;
}

export function specErrors(v: SpecValue): Partial<Record<SpecField, string>> {
  const errors: Partial<Record<SpecField, string>> = {};
  const name = nameError(v.name);
  if (name) errors.name = name;
  const names = parseSpecNames(v.specNames);
  if (names.length === 0) {
    errors.specNames = '至少要有一個規格名稱';
    return errors;
  }
  const tooLong = names.find((n) => codePoints(n) > SPEC_NAME_MAX);
  if (tooLong !== undefined) {
    errors.specNames = `規格名稱最多 ${SPEC_NAME_MAX} 字：「${shorten(tooLong)}」太長了`;
    return errors;
  }
  const seen = new Set<string>();
  for (const n of names) {
    if (seen.has(n)) {
      errors.specNames = `規格名稱「${n}」重複了`;
      break;
    }
    seen.add(n);
  }
  return errors;
}

export function specPayload(v: SpecValue): SpecTemplateWrite {
  return { name: v.name.trim(), specNames: parseSpecNames(v.specNames) };
}
