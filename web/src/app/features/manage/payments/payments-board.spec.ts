import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { PaymentTotalsSchema } from '../../../core/api/gen/buygo/v1/common_pb';
import { Viewport } from '../../../core/layout/viewport';
import { PaymentsBoardComponent } from './payments-board';

const totals = (extra = {}) =>
  create(PaymentTotalsSchema, {
    pendingCount: 3,
    pendingAmount: 2580n,
    confirmedAmount: 12400n,
    unpaidCount: 2,
    unpaidAmount: 1500n,
    overpaidCount: 1,
    overpaidAmount: 60n,
    payableTotal: 16480n,
    ...extra,
  });

function setup(inputs: Record<string, unknown> = {}, wide = true) {
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    providers: [provideRouter([]), { provide: Viewport, useValue: { wide: signal(wide) } }],
  });
  const fixture = TestBed.createComponent(PaymentsBoardComponent);
  const all: Record<string, unknown> = {
    chips: [{ key: '0', label: '全部', count: 3 }],
    current: '0',
    notFoundText: '找不到這個團購',
    cards: [],
    emptyText: '沒有待確認的付款',
    link: () => ({ text: '查看訂單', commands: [] }),
    totalsLabel: '這個團購的收款',
    ...inputs,
  };
  for (const [name, value] of Object.entries(all)) fixture.componentRef.setInput(name, value);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  return { fixture, el, block: () => el.querySelector('[data-testid="payment-totals"]') };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

describe('PaymentsBoardComponent', () => {
  it('asks for the member, the contact or the last five digits', () => {
    const { el } = setup();
    const box = el.querySelector('[data-testid="payments-search"]') as HTMLInputElement;
    expect(box.placeholder).toBe('搜尋成員、聯絡方式或後五碼');
    expect(text(box.closest('label'))).toBe('搜尋成員、聯絡方式或後五碼');
  });

  it('has no 收款 block without totals', () => {
    expect(setup().block()).toBeNull();
    expect(setup({ totals: undefined }).block()).toBeNull();
  });

  it('shows the lines in order with the hint, beside the list on a wide screen', () => {
    const { block } = setup({ totals: totals() });
    const el = block() as HTMLElement;
    expect(el.getAttribute('aria-label')).toBe('這個團購的收款');
    expect(text(el.querySelector('h2'))).toBe('收款');
    expect(Array.from(el.querySelectorAll('ui-summary-line')).map(text)).toEqual([
      '待確認 3 筆NT$2,580',
      '已確認NT$12,400',
      '未付清 2 人NT$1,500',
      '應退 1 人NT$60',
      '應付合計NT$16,480',
    ]);
    expect(el.querySelector('ui-summary-line')?.classList.contains('is-warn')).toBe(true);
    expect(el.querySelector('ui-summary-line.is-sum')).toBeTruthy();
    expect(text(el.querySelector('.hint'))).toBe('待確認的付款，你按「確認」後才算進已確認。');
    expect(el.closest('ui-columns')).toBeTruthy();
  });

  it('leaves out 應退 at 0 but keeps 待確認 0 筆 and 未付清 0 人', () => {
    const empty = create(PaymentTotalsSchema, { payableTotal: 500n });
    const { block } = setup({ totals: empty });
    const lines = Array.from((block() as HTMLElement).querySelectorAll('ui-summary-line')).map(
      text,
    );
    expect(lines).toEqual(['待確認 0 筆NT$0', '已確認NT$0', '未付清 0 人NT$0', '應付合計NT$500']);
  });

  it('folds to one line on a phone and opens to the same lines, drawn once', () => {
    const { el, fixture, block } = setup({ totals: totals() }, false);
    const section = block() as HTMLElement;
    expect(el.querySelectorAll('[data-testid="payment-totals"]')).toHaveLength(1);
    expect(section.getAttribute('aria-label')).toBe('這個團購的收款');
    expect(el.querySelector('ui-summary')).toBeNull();
    const fold = section.querySelector('ui-fold') as HTMLElement;
    expect(text(fold.querySelector('summary'))).toBe('已確認 NT$12,400 · 應付合計 NT$16,480');
    (fold.querySelector('summary') as HTMLElement).click();
    fixture.detectChanges();
    expect(section.querySelectorAll('ui-summary-line')).toHaveLength(5);
    expect(text(section.querySelector('.hint'))).toContain('你按「確認」後');
  });

  it('keeps the block while the list loads again and when the filtered list is empty', () => {
    const { fixture, block } = setup({ totals: totals(), loading: true });
    expect(block()).toBeTruthy();
    fixture.componentRef.setInput('loading', false);
    fixture.componentRef.setInput('query', 'zzz');
    fixture.detectChanges();
    expect(text(fixture.nativeElement)).toContain('沒有符合的人');
    expect(block()).toBeTruthy();
  });

  it('has no block when the page is not found or the first load failed', () => {
    expect(setup({ totals: totals(), notFound: true }).block()).toBeNull();
    expect(setup({ totals: null, loadFailed: { reason: 'x' } }).block()).toBeNull();
  });

  it('offers 清除搜尋 only when a search matches nobody', () => {
    const { fixture, el } = setup();
    expect(el.querySelector('ui-empty button')).toBeNull();
    let cleared = 0;
    fixture.componentInstance.clearSearch.subscribe(() => cleared++);
    fixture.componentRef.setInput('query', 'zzz');
    fixture.detectChanges();
    const button = el.querySelector('ui-empty button') as HTMLButtonElement;
    expect(text(button)).toBe('清除搜尋');
    button.click();
    expect(cleared).toBe(1);
  });
});
