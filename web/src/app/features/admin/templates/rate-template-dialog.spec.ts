import { Component } from '@angular/core';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  type RateRoundingTemplate,
  RateRoundingTemplateSchema,
  RoundingMethod,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { RateTemplateWrite } from '../../../core/groupbuy/groupbuy.service';
import { UiDialog, type UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { RateTemplateDialogComponent, type RateTemplateDialogData } from './rate-template-dialog';

@Component({ template: '' })
class Host {}

type Run = RateTemplateDialogData['run'];

const stored = create(RateRoundingTemplateSchema, {
  id: 'r1',
  name: '韓國代購',
  sourceCurrency: 'KRW',
  exchangeRate: '0.0270',
  rounding: { method: RoundingMethod.ROUND, digit: 1 },
});

let fixture: ComponentFixture<Host>;

async function settle() {
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
}

const removeFn = vi.fn();

async function open(template: RateRoundingTemplate | null = null, run?: Run) {
  const runFn = vi.fn<Run>(run ?? (() => Promise.resolve()));
  const ref = TestBed.inject(UiDialog).open<
    RateTemplateDialogComponent,
    RateTemplateDialogData,
    boolean
  >(RateTemplateDialogComponent, {
    size: 'form',
    data: { template, run: runFn, remove: removeFn },
  });
  const closed = vi.fn();
  ref.closed.subscribe(closed);
  await settle();
  return { ref: ref as UiDialogRef<boolean>, run: runFn, closed };
}

const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]')!;
const field = (name: string) =>
  dialog().querySelector<HTMLInputElement | HTMLSelectElement>(`[data-field="${name}"]`)!;
const button = (text: string) =>
  Array.from(dialog().querySelectorAll('button')).find((b) => b.textContent?.trim() === text)!;
/** The message under a field: the element its aria-describedby points at, while the field is invalid. */
const fieldError = (name: string) => {
  const f = field(name);
  if (f.getAttribute('aria-invalid') !== 'true') return '';
  return (
    document.getElementById(f.getAttribute('aria-describedby') ?? '')?.textContent?.trim() ?? ''
  );
};

function type(name: string, value: string) {
  const input = field(name) as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

function pick(name: string, label: string) {
  const select = field(name) as HTMLSelectElement;
  const index = Array.from(select.options).findIndex((o) => o.textContent?.trim() === label);
  expect(index, `${name} has an option ${label}`).toBeGreaterThanOrEqual(0);
  select.selectedIndex = index;
  select.dispatchEvent(new Event('change', { bubbles: true }));
}

async function press(text: string) {
  button(text).click();
  await settle();
  await settle();
}

async function fillGood() {
  type('name', '  日本代購  ');
  type('sourceCurrency', 'JPY');
  type('exchangeRate', '0.2150');
  await settle();
}

beforeEach(() => {
  fixture = TestBed.createComponent(Host);
  fixture.autoDetectChanges();
});

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('RateTemplateDialogComponent: new', () => {
  it('has the five fields, 新增 and 取消', async () => {
    await open();
    expect(dialog().querySelector('h3')?.textContent).toBe('新增匯率進位模板');
    const labels = Array.from(dialog().querySelectorAll('label')).map((l) =>
      l.firstElementChild?.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(labels).toEqual(['名稱', '來源幣別', '匯率', '進位方式', '進位位數']);
    expect(button('新增')).toBeDefined();
    expect(button('取消')).toBeDefined();
  });

  it('starts with JPY, 無條件進位 and 個位', async () => {
    await open();
    expect(field('sourceCurrency').value).toBe('JPY');
    expect(field('name').value).toBe('');
    expect(field('exchangeRate').value).toBe('');
    const selected = (n: string) =>
      (field(n) as HTMLSelectElement).selectedOptions[0].textContent?.trim();
    expect(selected('method')).toBe('無條件進位');
    expect(selected('digit')).toBe('個位');
  });

  it('offers the rounding methods and digits the settings page offers', async () => {
    await open();
    const texts = (n: string) =>
      Array.from((field(n) as HTMLSelectElement).options).map((o) => o.textContent?.trim());
    expect(texts('method')).toEqual(['無條件進位', '四捨五入', '無條件捨去']);
    expect(texts('digit')).toEqual(['個位', '十位', '百位']);
  });

  it('sends the trimmed name and the rate exactly as typed, then closes with true', async () => {
    const { run, closed } = await open();
    await fillGood();
    pick('method', '四捨五入');
    pick('digit', '十位');
    await press('新增');
    expect(run).toHaveBeenCalledTimes(1);
    const [payload, editing] = run.mock.calls[0] as [RateTemplateWrite, unknown];
    expect(payload).toEqual({
      name: '日本代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.2150',
      rounding: { method: RoundingMethod.ROUND, digit: 1 },
    });
    expect(editing).toBeNull();
    expect(closed).toHaveBeenCalledWith(true);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it('sends nothing for a blank form, shows each error at its field and focuses the first', async () => {
    const { run } = await open();
    type('sourceCurrency', 'jpy');
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('name')).toBe('請填寫名稱');
    expect(fieldError('sourceCurrency')).toContain('三個大寫英文字母');
    expect(fieldError('exchangeRate')).toBeTruthy();
    expect(document.activeElement).toBe(field('name'));
    expect(dialog().querySelector('[role="alert"]')).toBeNull();
  });

  it('focuses the rate when only it is wrong', async () => {
    const { run } = await open();
    type('name', '日本');
    type('exchangeRate', '0');
    await press('新增');
    expect(run).not.toHaveBeenCalled();
    expect(fieldError('exchangeRate')).toContain('大於 0');
    expect(document.activeElement).toBe(field('exchangeRate'));
  });

  it('shows an error when leaving a field, not while typing', async () => {
    await open();
    type('name', '代'.repeat(51));
    await settle();
    expect(fieldError('name')).toBe('');
    field('name').dispatchEvent(new Event('blur'));
    await settle();
    expect(fieldError('name')).toContain('50');
    type('name', '代'.repeat(50));
    await settle();
    expect(fieldError('name')).toBe('');
  });

  it('puts a server refusal by the buttons and keeps every input', async () => {
    const { run, closed } = await open(null, () =>
      Promise.reject(new Error('exchange_rate 必須是數字')),
    );
    await fillGood();
    await press('新增');
    expect(run).toHaveBeenCalledTimes(1);
    expect(dialog().querySelector('[role="alert"]')?.textContent).toContain(
      'exchange_rate 必須是數字',
    );
    expect(field('name').value).toBe('  日本代購  ');
    expect(field('exchangeRate').value).toBe('0.2150');
    expect(closed).not.toHaveBeenCalled();
    // Pressing again tries again.
    await press('新增');
    expect(run).toHaveBeenCalledTimes(2);
  });

  it('cannot be closed or sent twice while saving', async () => {
    let finish!: () => void;
    const { run, ref } = await open(null, () => new Promise<void>((resolve) => (finish = resolve)));
    await fillGood();
    button('新增').click();
    await settle();
    expect(ref.submitting()).toBe(true);
    button('新增').click();
    await settle();
    expect(run).toHaveBeenCalledTimes(1);
    ref.requestClose();
    await settle();
    expect(document.querySelector('[role="dialog"]')).not.toBeNull();
    finish();
    await settle();
    await settle();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it('closes with 取消 and sends nothing', async () => {
    const { run, closed } = await open();
    type('name', '寫到一半');
    await press('取消');
    expect(run).not.toHaveBeenCalled();
    expect(closed).toHaveBeenCalledWith(undefined);
  });

  it('has the first field focused when it opens', async () => {
    await open();
    await new Promise((r) => setTimeout(r));
    expect(document.activeElement).toBe(field('name'));
  });
});

describe('RateTemplateDialogComponent: edit', () => {
  it('is prefilled with the template and says 編輯 and 儲存', async () => {
    await open(stored);
    expect(dialog().querySelector('h3')?.textContent).toBe('編輯匯率進位模板');
    expect(field('name').value).toBe('韓國代購');
    expect(field('sourceCurrency').value).toBe('KRW');
    expect(field('exchangeRate').value).toBe('0.0270');
    const selected = (n: string) =>
      (field(n) as HTMLSelectElement).selectedOptions[0].textContent?.trim();
    expect(selected('method')).toBe('四捨五入');
    expect(selected('digit')).toBe('十位');
    expect(button('儲存')).toBeDefined();
    expect(button('新增')).toBeUndefined();
  });

  it('sends the edited values with the template it edits', async () => {
    const { run, closed } = await open(stored);
    type('exchangeRate', '0.0280');
    await press('儲存');
    const [payload, editing] = run.mock.calls[0] as [RateTemplateWrite, { id: string }];
    expect(payload).toEqual({
      name: '韓國代購',
      sourceCurrency: 'KRW',
      exchangeRate: '0.0280',
      rounding: { method: RoundingMethod.ROUND, digit: 1 },
    });
    expect(editing.id).toBe('r1');
    expect(closed).toHaveBeenCalledWith(true);
  });

  it('keeps a stored digit that the settings page has no word for', async () => {
    const odd = create(RateRoundingTemplateSchema, {
      id: 'r2',
      name: '千位',
      sourceCurrency: 'JPY',
      exchangeRate: '1',
      rounding: { method: RoundingMethod.CEIL, digit: 3 },
    });
    const { run } = await open(odd);
    expect((field('digit') as HTMLSelectElement).selectedOptions).toHaveLength(1);
    await press('儲存');
    const payload = run.mock.calls[0][0] as RateTemplateWrite;
    expect(payload.rounding.digit).toBe(3);
  });

  it('opens a currency the settings list lacks as it is', async () => {
    const eur = create(RateRoundingTemplateSchema, {
      id: 'r3',
      name: '歐洲',
      sourceCurrency: 'EUR',
      exchangeRate: '34.5',
      rounding: { method: RoundingMethod.FLOOR, digit: 0 },
    });
    await open(eur);
    expect(field('sourceCurrency').value).toBe('EUR');
  });
});

describe('RateTemplateDialogComponent: 刪除', () => {
  it('is not on the form that adds a template', async () => {
    await open();
    expect(button('刪除')).toBeUndefined();
  });

  it('is on the form that edits one: it closes the dialog and hands the template to the page', async () => {
    const { run, closed } = await open(stored);
    await press('刪除');
    expect(removeFn).toHaveBeenCalledWith(stored);
    expect(run).not.toHaveBeenCalled();
    expect(closed).toHaveBeenCalledWith(undefined);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});
