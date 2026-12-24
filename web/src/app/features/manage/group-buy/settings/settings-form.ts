import { create } from '@bufbuild/protobuf';
import { timestampDate, timestampFromDate } from '@bufbuild/protobuf/wkt';
import { FormControl, FormGroup, Validators, type AbstractControl } from '@angular/forms';
import {
  type GroupBuySettings,
  GroupBuySettingsSchema,
  PaymentTiming,
  PickupInfoMode,
  PickupTiming,
  PickupType,
  PricingMode,
  ProxyFeeKind,
  RoundingMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { isAboveZero, parsePrice, parseRate } from '../../../../shared/utils/amount';
import { HTTPS_LINK_MESSAGE, httpsLink } from '../../../../shared/utils/https-link';
import { fromInput, toInput } from '../../../../shared/utils/local-time';
import { parseWholeNumber } from '../../../../shared/utils/whole-number';
import {
  contactsArray,
  contactsVisibility,
  fillContacts,
  storedVisibility,
  toOrganizerContacts,
} from '../../settings-blocks/organizer-contacts-form';
import { itemVisibility, storedItemVisibility } from '../../settings-blocks/visibility-block';

/** Backend limits (service/groupbuy_settings.go), kept in the inputs' maxlength. */
export const LIMITS = {
  title: 100,
  description: 5000,
  notice: 5000,
  expectedArrival: 200,
  transfer: 1000,
  pickupNote: 30,
} as const;

/** ProxySettings' bounds (PX-01, PX-24). */
export const PENDING_LIMIT = { default: 20, max: 50 } as const;
export const MAX_FIXED_FEE = 1_000_000_000;

export const FEE_KINDS = [
  { value: ProxyFeeKind.NONE, label: '不另外收' },
  { value: ProxyFeeKind.FIXED, label: '每件固定金額' },
  { value: ProxyFeeKind.PERCENT, label: '商品金額的百分比' },
] as const;

/** The order the pickup types are listed in. */
export const PICKUP_TYPES = [
  { type: PickupType.SELF, key: 'self', label: '自取' },
  { type: PickupType.STORE, key: 'store', label: '店到店' },
  { type: PickupType.HOME, key: 'home', label: '宅配' },
] as const;
export type PickupKey = (typeof PICKUP_TYPES)[number]['key'];

export const CURRENCIES = [
  { code: 'JPY', label: 'JPY 日圓' },
  { code: 'KRW', label: 'KRW 韓元' },
  { code: 'USD', label: 'USD 美元' },
  { code: 'TWD', label: 'TWD 新台幣' },
] as const;

export const ROUNDING_METHODS = [
  { value: RoundingMethod.CEIL, label: '無條件進位' },
  { value: RoundingMethod.ROUND, label: '四捨五入' },
  { value: RoundingMethod.FLOOR, label: '無條件捨去' },
] as const;

export const ROUNDING_DIGITS = [
  { value: 0, label: '個位' },
  { value: 1, label: '十位' },
  { value: 2, label: '百位' },
] as const;

/** Words for the digits beyond the ones the select offers (a template made through the API). */
const FAR_DIGIT_LABELS: Record<number, string> = { 3: '千位', 4: '萬位' };

/** 「個位」「十位」「百位」; the same words wherever a rounding digit is shown. */
export function digitLabel(digit: number): string {
  return (
    ROUNDING_DIGITS.find((d) => d.value === digit)?.label ??
    FAR_DIGIT_LABELS[digit] ??
    `10 的 ${digit} 次方位`
  );
}

/** 「無條件進位到個位」: the rounding of a rate template or of the settings, in words. */
export function describeRounding(method: RoundingMethod | undefined, digit = 0): string {
  const m = ROUNDING_METHODS.find((x) => x.value === method)?.label ?? '';
  return `${m}到${digitLabel(digit)}`;
}

function pickupGroup() {
  return new FormGroup({
    enabled: new FormControl(false, { nonNullable: true }),
    fee: new FormControl(0, { nonNullable: true }),
    note: new FormControl('', {
      nonNullable: true,
      validators: [Validators.maxLength(LIMITS.pickupNote)],
    }),
  });
}

function text(max: number, required = false) {
  return new FormControl('', {
    nonNullable: true,
    validators: required
      ? [Validators.required, notBlank, Validators.maxLength(max)]
      : [Validators.maxLength(max)],
  });
}

function notBlank(c: AbstractControl): { blank: true } | null {
  return typeof c.value === 'string' && c.value.length > 0 && c.value.trim() === ''
    ? { blank: true }
    : null;
}

function rate(c: AbstractControl): { rate: true } | null {
  const v = String(c.value ?? '');
  if (v === '') return null; // Validators.required speaks for empty
  const parsed = parseRate(v);
  return parsed !== null && isAboveZero(parsed) ? null : { rate: true };
}

function deadline(c: AbstractControl): { deadline: true } | null {
  const v = String(c.value ?? '');
  return v === '' || fromInput(v) ? null : { deadline: true };
}

function fee(c: AbstractControl): { fee: true } | null {
  const v = c.value;
  return v === null ||
    v === '' ||
    (Number.isInteger(Number(v)) && Number(v) >= 0 && Number(v) <= 1_000_000)
    ? null
    : { fee: true };
}

function pendingLimit(c: AbstractControl): { limit: true } | null {
  const n = parseWholeNumber(String(c.value ?? ''));
  return n !== null && n >= 1 && n <= PENDING_LIMIT.max ? null : { limit: true };
}

/** A fee field is checked only while its kind is the chosen one: the other is not sent. */
function whenKind(kind: ProxyFeeKind, check: (typed: string) => boolean, error: string) {
  return (c: AbstractControl): Record<string, true> | null =>
    c.parent?.get('proxyFeeKind')?.value !== kind || check(String(c.value ?? ''))
      ? null
      : { [error]: true };
}

/** Whole NT$ per piece, 1 to 1,000,000,000 (PX-24). */
function isFixedFee(typed: string): boolean {
  const n = parseWholeNumber(typed);
  return n !== null && n >= 1 && n <= MAX_FIXED_FEE;
}

/** Above 0, at most 100, at most 2 decimals (PX-24); compared without floats. */
function isPercent(typed: string): boolean {
  const parsed = parsePrice(typed);
  if (parsed === null || !isAboveZero(parsed)) return false;
  const [whole, fraction = ''] = parsed.split('.');
  return BigInt(whole) < 100n || (BigInt(whole) === 100n && !isAboveZero(fraction));
}

/** The settings form: every field the group-buy settings page edits. */
export function settingsForm() {
  const form = new FormGroup({
    title: text(LIMITS.title, true),
    coverImageKey: new FormControl('', { nonNullable: true }),
    description: text(LIMITS.description),
    expectedArrivalText: text(LIMITS.expectedArrival),
    noticeText: text(LIMITS.notice),
    deadline: new FormControl('', { nonNullable: true, validators: [deadline] }),
    sourceCurrency: new FormControl('JPY', {
      nonNullable: true,
      validators: [Validators.required],
    }),
    exchangeRate: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, rate],
    }),
    roundingMethod: new FormControl<RoundingMethod>(RoundingMethod.CEIL, { nonNullable: true }),
    roundingDigit: new FormControl(0, { nonNullable: true }),
    pickupTiming: new FormControl<PickupTiming>(PickupTiming.AT_ORDER, { nonNullable: true }),
    self: pickupGroup(),
    store: pickupGroup(),
    home: pickupGroup(),
    storeInfoMode: new FormControl<PickupInfoMode>(PickupInfoMode.COLLECT, { nonNullable: true }),
    storeExternalUrl: new FormControl('', { nonNullable: true, validators: [httpsLink] }),
    paymentTiming: new FormControl<PaymentTiming>(PaymentTiming.AT_ORDER, { nonNullable: true }),
    cash: new FormControl(true, { nonNullable: true }),
    transfer: new FormControl(false, { nonNullable: true }),
    transferInstructions: text(LIMITS.transfer),
    organizerContacts: contactsArray(),
    organizerVisibility: contactsVisibility(),
    visibility: itemVisibility(),
    proxyProposalsOpen: new FormControl(false, { nonNullable: true }),
    proxyPendingLimit: new FormControl(String(PENDING_LIMIT.default), {
      nonNullable: true,
      validators: [pendingLimit],
    }),
    proxyFeeKind: new FormControl<ProxyFeeKind>(ProxyFeeKind.NONE, { nonNullable: true }),
    proxyFeeAmount: new FormControl('', {
      nonNullable: true,
      validators: [whenKind(ProxyFeeKind.FIXED, isFixedFee, 'fixedFee')],
    }),
    proxyFeePercent: new FormControl('', {
      nonNullable: true,
      validators: [whenKind(ProxyFeeKind.PERCENT, isPercent, 'percent')],
    }),
  });
  form.controls.proxyFeeKind.valueChanges.subscribe(() => {
    form.controls.proxyFeeAmount.updateValueAndValidity();
    form.controls.proxyFeePercent.updateValueAndValidity();
  });
  for (const { key } of PICKUP_TYPES) form.controls[key].controls.fee.addValidators(fee);
  return form;
}
export type SettingsForm = ReturnType<typeof settingsForm>;
export type SettingsValue = ReturnType<SettingsForm['getRawValue']>;

/** Fills the form from stored settings (nothing given: the new-group-buy defaults). */
export function settingsValue(s?: GroupBuySettings): SettingsValue {
  const value = settingsForm().getRawValue();
  if (!s) return value;
  const pickup = (type: PickupType) => s.pickupOptions.find((o) => o.type === type);
  const store = pickup(PickupType.STORE);
  return {
    ...value,
    title: s.title,
    coverImageKey: s.coverImageKey,
    description: s.description,
    expectedArrivalText: s.expectedArrivalText,
    noticeText: s.noticeText,
    deadline: s.deadline ? toInput(timestampDate(s.deadline)) : '',
    sourceCurrency: s.sourceCurrency || value.sourceCurrency,
    exchangeRate: s.exchangeRate,
    roundingMethod: s.rounding?.method || value.roundingMethod,
    roundingDigit: s.rounding?.digit ?? 0,
    pickupTiming: s.pickupTiming || value.pickupTiming,
    self: pickupValue(pickup(PickupType.SELF)),
    store: pickupValue(store),
    home: pickupValue(pickup(PickupType.HOME)),
    storeInfoMode: store?.infoMode || PickupInfoMode.COLLECT,
    storeExternalUrl: store?.externalUrl ?? '',
    paymentTiming: s.paymentTiming || value.paymentTiming,
    cash: s.payment?.cashEnabled ?? false,
    transfer: s.payment?.transferEnabled ?? false,
    transferInstructions: s.payment?.transferInstructions ?? '',
    organizerContacts: (s.organizerContacts?.contacts ?? []).map((c) => ({
      label: c.label,
      platform: c.platform,
      handle: c.handle,
    })),
    organizerVisibility: storedVisibility(s.organizerContacts),
    visibility: storedItemVisibility(s.visibility),
    proxyProposalsOpen: s.proxy?.proposalsOpen ?? false,
    proxyPendingLimit: String(s.proxy?.pendingLimit || PENDING_LIMIT.default),
    proxyFeeKind: s.proxy?.feeKind || ProxyFeeKind.NONE,
    proxyFeeAmount: s.proxy?.feeAmount ? String(s.proxy.feeAmount) : '',
    proxyFeePercent: s.proxy?.feePercent ?? '',
  };
}

/**
 * Fills the form from stored settings: the contact rows first (the form
 * array has to have a row for each), then everything else; nothing is dirty.
 */
export function resetSettingsForm(form: SettingsForm, s?: GroupBuySettings): void {
  fillContacts(form.controls.organizerContacts, s?.organizerContacts);
  form.reset(settingsValue(s));
}

function pickupValue(o: { fee: bigint; note: string } | undefined) {
  return { enabled: !!o, fee: o ? Number(o.fee) : 0, note: o?.note ?? '' };
}

/**
 * The proxy settings to send. Always sent, with the kind and the field that
 * goes with it: an unspecified kind is saved as no fee (PX-01).
 */
function toProxy(v: SettingsValue) {
  const fixed = v.proxyFeeKind === ProxyFeeKind.FIXED;
  const percent = v.proxyFeeKind === ProxyFeeKind.PERCENT;
  return {
    proposalsOpen: v.proxyProposalsOpen,
    pendingLimit: parseWholeNumber(v.proxyPendingLimit) ?? 0,
    feeKind: fixed || percent ? v.proxyFeeKind : ProxyFeeKind.NONE,
    feeAmount: fixed ? BigInt(parseWholeNumber(v.proxyFeeAmount) ?? 0) : 0n,
    feePercent: percent ? (parsePrice(v.proxyFeePercent) ?? v.proxyFeePercent.trim()) : '',
  };
}

/** Whether saving `next` would charge a different proxy fee than `prev` does. */
export function proxyFeeChanged(prev?: GroupBuySettings, next?: GroupBuySettings): boolean {
  const fee = (s?: GroupBuySettings) => {
    const p = s?.proxy;
    if (p?.feeKind === ProxyFeeKind.FIXED) return `fixed ${p.feeAmount}`;
    if (p?.feeKind === ProxyFeeKind.PERCENT) {
      // 「3」, 「3.0」 and 「03」 are the same fee.
      const [whole, fraction = ''] = p.feePercent.split('.');
      return `percent ${BigInt(whole || 0)}.${fraction.padEnd(2, '0')}`;
    }
    return 'none';
  };
  return fee(prev) !== fee(next);
}

/**
 * The full GroupBuySettings to send. What the page does not edit (pricing
 * mode, the actual exchange rate: the 費用與獲利 tab's) comes from `base`.
 */
export function toSettings(v: SettingsValue, base?: GroupBuySettings): GroupBuySettings {
  const when = v.deadline
    ? fromInput(v.deadline, undefined, base?.deadline ? timestampDate(base.deadline) : undefined)
    : undefined;
  const pickupOptions = PICKUP_TYPES.filter(({ key }) => v[key].enabled).map(({ type, key }) => {
    const store = type === PickupType.STORE;
    const external = store && v.storeInfoMode === PickupInfoMode.EXTERNAL_LINK;
    return {
      type,
      fee: BigInt(Number(v[key].fee) || 0),
      note: v[key].note.trim(),
      infoMode: external ? PickupInfoMode.EXTERNAL_LINK : PickupInfoMode.COLLECT,
      externalUrl: external ? v.storeExternalUrl.trim() : '',
    };
  });
  return create(GroupBuySettingsSchema, {
    title: v.title.trim(),
    description: v.description,
    coverImageKey: v.coverImageKey,
    deadline: when ? timestampFromDate(when) : undefined,
    sourceCurrency: v.sourceCurrency,
    exchangeRate: parseRate(v.exchangeRate) ?? v.exchangeRate.trim(),
    actualExchangeRate: base?.actualExchangeRate ?? '',
    rounding: { method: v.roundingMethod, digit: v.roundingDigit },
    pricingMode: base?.pricingMode ?? PricingMode.UNSPECIFIED,
    noticeText: v.noticeText,
    expectedArrivalText: v.expectedArrivalText,
    pickupTiming: v.pickupTiming,
    paymentTiming: v.paymentTiming,
    payment: {
      cashEnabled: v.cash,
      transferEnabled: v.transfer,
      transferInstructions: v.transferInstructions,
    },
    pickupOptions,
    organizerContacts: toOrganizerContacts(v.organizerContacts, v.organizerVisibility),
    visibility: v.visibility,
    proxy: toProxy(v),
  });
}

/** The line under a field when it is wrong (frontend.md: replaces the hint). */
export function fieldError(c: AbstractControl, label: string): string {
  const e = c.errors;
  if (!e) return '';
  if (e['required'] || e['blank']) return `請填寫${label}`;
  if (e['maxlength']) return `${label}最多 ${e['maxlength'].requiredLength} 字`;
  if (e['rate']) return '請填大於 0 的數字，最多 6 位小數';
  if (e['deadline']) return '請填完整的日期與時間';
  if (e['url']) return HTTPS_LINK_MESSAGE;
  if (e['fee']) return '請填 0 以上的整數';
  if (e['limit']) return `請填 1 到 ${PENDING_LIMIT.max} 的整數`;
  if (e['fixedFee']) return '請填 1 到 1,000,000,000 的整數';
  if (e['percent']) return '請填大於 0、最多 100 的數字，最多 2 位小數';
  return `${label}不正確`;
}
