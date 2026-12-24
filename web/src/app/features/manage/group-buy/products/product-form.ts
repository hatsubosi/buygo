import { create } from '@bufbuild/protobuf';
import {
  FormArray,
  FormControl,
  FormGroup,
  Validators,
  type AbstractControl,
  type ValidationErrors,
} from '@angular/forms';
import {
  BundleOpening,
  type Product,
  type ProductInput,
  ProductInputSchema,
  type ProductSpec,
  RoundingMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { isAboveZero, parsePrice, parseRate } from '../../../../shared/utils/amount';
import { HTTPS_LINK_MESSAGE, httpsLink } from '../../../../shared/utils/https-link';

/** Backend limits (service/groupbuy_product.go). */
export const PRODUCT_LIMITS = { name: 100, description: 5000, specName: 50 } as const;

const MAX_COUNT = 1_000_000;

/** Typed price, read like every amount field (`parsePrice`); '' when blank. */
function sentPrice(typed: string): string {
  return parsePrice(typed) ?? typed.trim();
}

/** Typed rate as `parseRate` reads it (no commas); '' when blank. */
function sentRate(typed: string): string {
  return parseRate(typed) ?? typed.trim();
}

function price(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '').trim();
  return v === '' || parsePrice(v) !== null ? null : { price: true };
}

function rate(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '').trim();
  if (v === '') return null;
  const parsed = parseRate(v);
  return parsed !== null && isAboveZero(parsed) ? null : { rate: true };
}

function notBlank(c: AbstractControl): ValidationErrors | null {
  return typeof c.value === 'string' && c.value !== '' && c.value.trim() === ''
    ? { blank: true }
    : null;
}

/** Empty means "no limit"; otherwise a whole number from `min`. */
function count(min: number) {
  return (c: AbstractControl): ValidationErrors | null => {
    const v = c.value;
    if (v === null || v === '') return null;
    const n = Number(v);
    return Number.isInteger(n) && n >= min && n <= MAX_COUNT ? null : { count: { min } };
  };
}

/** A-1e: names compared trimmed must differ. */
function distinctNames(c: AbstractControl): ValidationErrors | null {
  const names = (c as FormArray<SpecGroup>).controls
    .map((g) => g.controls.name.value.trim())
    .filter((n) => n !== '');
  return new Set(names).size === names.length ? null : { duplicate: true };
}

export function specGroup(s?: Partial<SpecValue>) {
  return new FormGroup({
    id: new FormControl(s?.id ?? '', { nonNullable: true }),
    name: new FormControl(s?.name ?? '', {
      nonNullable: true,
      validators: [Validators.required, notBlank, Validators.maxLength(PRODUCT_LIMITS.specName)],
    }),
    /** Empty: the product's price (PR-13). */
    priceOriginal: new FormControl(s?.priceOriginal ?? '', {
      nonNullable: true,
      validators: [price],
    }),
    maxQuantity: new FormControl<number | null>(s?.maxQuantity ?? null, [count(0)]),
    perPersonLimit: new FormControl<number | null>(s?.perPersonLimit ?? null, [count(1)]),
    imageKey: new FormControl(s?.imageKey ?? '', { nonNullable: true }),
    imageUrl: new FormControl(s?.imageUrl ?? '', { nonNullable: true }),
    externalImageUrl: new FormControl(s?.externalImageUrl ?? '', { nonNullable: true }),
    sourceUrl: new FormControl(s?.sourceUrl ?? '', { nonNullable: true, validators: [httpsLink] }),
    /** A bundle product's count per bundle (BD-01); null on an ordinary spec. */
    bundleQuantity: new FormControl<number | null>(s?.bundleQuantity ?? null),
    /** Not edited: a spec somebody ordered cannot be removed (PR-05). */
    ordered: new FormControl(s?.ordered ?? 0, { nonNullable: true }),
  });
}
export type SpecGroup = ReturnType<typeof specGroup>;

/** The most a bundle product may open, and the most of a piece in one (BD-01). */
export const BUNDLE_LIMITS = { bundles: 100, quantity: 1000, pieces: 100 } as const;

/** A whole number from 1 to `max`; empty is an error. */
function wholeTo(max: number) {
  return (c: AbstractControl): ValidationErrors | null => {
    const n = c.value === null || c.value === '' ? NaN : Number(c.value);
    return Number.isInteger(n) && n >= 1 && n <= max ? null : { whole: { max } };
  };
}

/** What a sub-item of a bundle product must have: its own price and its count. */
function requirePiece(g: SpecGroup): void {
  g.controls.priceOriginal.setValidators([Validators.required, price]);
  g.controls.priceOriginal.updateValueAndValidity();
  g.controls.bundleQuantity.setValidators([wholeTo(BUNDLE_LIMITS.quantity)]);
  g.controls.bundleQuantity.updateValueAndValidity();
}

/** A new sub-item: one in each bundle until changed. */
export function pieceGroup(s?: Partial<SpecValue>): SpecGroup {
  const g = specGroup({ bundleQuantity: 1, ...s });
  requirePiece(g);
  return g;
}
export interface SpecValue {
  id: string;
  name: string;
  priceOriginal: string;
  maxQuantity: number | null;
  perPersonLimit: number | null;
  imageKey: string;
  imageUrl: string;
  externalImageUrl: string;
  sourceUrl: string;
  bundleQuantity: number | null;
  ordered: number;
}

/** The product editor: the product, its overrides, and either one default spec or named specs. */
export function productForm(p?: Product) {
  const def = p?.specs.find((s) => s.isDefault);
  const named = p ? p.specs.filter((s) => !s.isDefault) : [];
  const unnamedSpec = specGroup(def ? specValue(def) : undefined);
  // The default spec has no name; its name control must not block the form.
  unnamedSpec.controls.name.clearValidators();
  unnamedSpec.controls.name.updateValueAndValidity();
  const form = new FormGroup({
    name: new FormControl(p?.name ?? '', {
      nonNullable: true,
      validators: [Validators.required, notBlank, Validators.maxLength(PRODUCT_LIMITS.name)],
    }),
    description: new FormControl(p?.description ?? '', {
      nonNullable: true,
      validators: [Validators.maxLength(PRODUCT_LIMITS.description)],
    }),
    priceOriginal: new FormControl(p?.priceOriginal ?? '', {
      nonNullable: true,
      validators: [Validators.required, price],
    }),
    sourceUrl: new FormControl(p?.sourceUrl ?? '', { nonNullable: true, validators: [httpsLink] }),
    ...imageControls(p),
    exchangeRate: new FormControl(p?.exchangeRate ?? '', { nonNullable: true, validators: [rate] }),
    /** UNSPECIFIED: use the group buy's rounding. */
    roundingMethod: new FormControl<RoundingMethod>(
      p?.rounding?.method ?? RoundingMethod.UNSPECIFIED,
      {
        nonNullable: true,
      },
    ),
    roundingDigit: new FormControl(p?.rounding?.digit ?? 0, { nonNullable: true }),
    /** 各規格自訂價格 (PR-13); off: every spec costs the product's price. */
    perSpecPrice: new FormControl(
      named.some((s) => s.priceOriginal !== ''),
      {
        nonNullable: true,
      },
    ),
    /** A bundle product (BD-01); chosen when the product is made, then fixed. */
    isBundle: new FormControl(!!p?.bundle, { nonNullable: true }),
    opening: new FormControl<BundleOpening>(p?.bundle?.opening ?? BundleOpening.MANAGERS, {
      nonNullable: true,
    }),
    maxBundles: new FormControl<number | null>(p?.bundle?.maxBundles ?? null),
    defaultSpec: unnamedSpec,
    specs: new FormArray(
      named.map((s) => specGroup(specValue(s))),
      [distinctNames],
    ),
  });
  if (p?.bundle) {
    for (const g of form.controls.specs.controls) requirePiece(g);
    form.controls.maxBundles.setValidators([wholeTo(BUNDLE_LIMITS.bundles)]);
    form.controls.maxBundles.updateValueAndValidity();
  }
  return form;
}
export type ProductForm = ReturnType<typeof productForm>;

function imageControls(p?: Product) {
  // An image an agent gave by address has no key; send the address back so it stays.
  const external = p && !p.imageKey ? p.imageUrl : '';
  return {
    imageKey: new FormControl(p?.imageKey ?? '', { nonNullable: true }),
    imageUrl: new FormControl(p?.imageUrl ?? '', { nonNullable: true }),
    externalImageUrl: new FormControl(external, { nonNullable: true }),
  };
}

function specValue(s: ProductSpec): SpecValue {
  return {
    id: s.id,
    name: s.name,
    priceOriginal: s.priceOriginal,
    maxQuantity: s.maxQuantity ?? null,
    perPersonLimit: s.perPersonLimit ?? null,
    imageKey: s.imageKey,
    imageUrl: s.imageUrl,
    externalImageUrl: s.imageKey ? '' : s.imageUrl,
    sourceUrl: s.sourceUrl,
    bundleQuantity: s.bundleQuantity ?? null,
    ordered: s.orderedQuantity,
  };
}

/**
 * 一般商品 / 套組 on a new product. A bundle product always has named sub-items
 * with their own prices; going back leaves them as ordinary specs.
 */
export function setBundle(form: ProductForm, on: boolean): void {
  form.controls.isBundle.setValue(on);
  const specs = form.controls.specs;
  form.controls.maxBundles.setValidators(on ? [wholeTo(BUNDLE_LIMITS.bundles)] : []);
  form.controls.maxBundles.updateValueAndValidity();
  if (on) {
    form.controls.perSpecPrice.setValue(true);
    if (specs.length === 0) specs.push(pieceGroup({ name: '' }));
    for (const g of specs.controls) {
      if (g.controls.bundleQuantity.value === null) g.controls.bundleQuantity.setValue(1);
      requirePiece(g);
    }
    return;
  }
  // A lone blank row was only the bundle's starting line.
  if (specs.length === 1 && specs.at(0).controls.name.value.trim() === '') specs.removeAt(0);
  for (const g of specs.controls) {
    g.controls.priceOriginal.setValidators([price]);
    g.controls.priceOriginal.updateValueAndValidity();
    g.controls.bundleQuantity.clearValidators();
    g.controls.bundleQuantity.setValue(null);
  }
}

/** 所有規格同價: drop the specs' own prices so none blocks the form or gets sent. */
export function clearSpecPrices(form: ProductForm): void {
  for (const g of form.controls.specs.controls) g.controls.priceOriginal.setValue('');
}

/** True once the product has named specs (the table and editor then show the spec list). */
export function hasVariants(form: ProductForm): boolean {
  return form.controls.specs.length > 0;
}

/**
 * 加規格. A product without variants becomes one with two: the first keeps
 * the default spec's ID and limits (its name, which the user types, becomes
 * the spec's new name), the second is new (A-1e). With variants, one more
 * new row.
 */
export function addSpec(form: ProductForm, name = ''): void {
  const specs = form.controls.specs;
  if (specs.length === 0) {
    const def = form.controls.defaultSpec.getRawValue();
    specs.push(specGroup({ ...def, name: '' }));
  }
  specs.push(specGroup({ name }));
  specs.markAsDirty();
}

/**
 * 套用規格模板: the template's names, after the ones already there (repeats
 * skipped). On a product without variants the first name goes to the default
 * spec, which keeps its ID.
 */
export function applySpecNames(form: ProductForm, names: readonly string[]): void {
  const specs = form.controls.specs;
  const have = new Set(specs.controls.map((g) => g.controls.name.value.trim()).filter(Boolean));
  const fresh = names.map((n) => n.trim()).filter((n) => n && !have.has(n));
  if (fresh.length === 0) return;
  if (specs.length === 0) {
    const def = form.controls.defaultSpec.getRawValue();
    specs.push(specGroup({ ...def, name: fresh.shift() }));
  } else {
    // Fill rows that are still blank first.
    for (const g of specs.controls) {
      if (fresh.length && g.controls.name.value.trim() === '')
        g.controls.name.setValue(fresh.shift() ?? '');
    }
  }
  for (const n of fresh) specs.push(specGroup({ name: n }));
  specs.markAsDirty();
}

/** The ProductInput to send: every existing spec keeps its ID (A-1e). */
export function toProductInput(form: ProductForm): ProductInput {
  const v = form.getRawValue();
  const spec = (s: SpecValue, name: string) => ({
    id: s.id,
    name,
    priceOriginal: name !== '' && v.perSpecPrice ? sentPrice(s.priceOriginal) : '',
    // A bundle's pieces take no cap: the number of bundles is the cap.
    maxQuantity: v.isBundle ? undefined : num(s.maxQuantity),
    perPersonLimit: num(s.perPersonLimit),
    imageKey: s.imageKey,
    externalImageUrl: s.imageKey ? '' : s.externalImageUrl,
    sourceUrl: s.sourceUrl.trim(),
    bundleQuantity: v.isBundle ? num(s.bundleQuantity) : undefined,
  });
  const specs = v.specs.length
    ? v.specs.map((s) => spec(s, s.name.trim()))
    : [spec(v.defaultSpec, '')];
  return create(ProductInputSchema, {
    name: v.name.trim(),
    description: v.description,
    imageKey: v.imageKey,
    externalImageUrl: v.imageKey ? '' : v.externalImageUrl,
    priceOriginal: sentPrice(v.priceOriginal),
    exchangeRate: sentRate(v.exchangeRate),
    rounding:
      v.roundingMethod === RoundingMethod.UNSPECIFIED
        ? undefined
        : { method: v.roundingMethod, digit: v.roundingDigit },
    sourceUrl: v.sourceUrl.trim(),
    specs,
    bundle: v.isBundle ? { opening: v.opening, maxBundles: Number(v.maxBundles ?? 0) } : undefined,
  });
}

function num(v: number | null): number | undefined {
  return v === null || (v as unknown) === '' ? undefined : Number(v);
}

/** The line under a field when it is wrong. */
export function productFieldError(c: AbstractControl, label: string): string {
  const e = c.errors;
  if (!e) return '';
  if (e['required'] || e['blank']) return `請填寫${label}`;
  if (e['maxlength']) return `${label}最多 ${e['maxlength'].requiredLength} 字`;
  if (e['price']) return '請填數字，最多 2 位小數';
  if (e['whole']) return `請填 1 到 ${e['whole'].max} 的整數`;
  if (e['rate']) return '請填大於 0 的數字，最多 6 位小數';
  if (e['url']) return HTTPS_LINK_MESSAGE;
  if (e['count'])
    return e['count'].min === 0 ? '請填 0 以上的整數，或留空' : '請填 1 以上的整數，或留空';
  if (e['duplicate']) return '規格名稱不能重複';
  return `${label}不正確`;
}
