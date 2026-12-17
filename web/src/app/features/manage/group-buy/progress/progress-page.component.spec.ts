import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderItemStatus as S,
  SpecSummaryRowSchema,
  StatusQuantitySchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { groupRows, ProgressPageComponent } from './progress-page.component';

function row(
  productId: string,
  product: string,
  specId: string,
  spec: string,
  quantities: Partial<Record<S, number>>,
  isDefault = false,
) {
  return create(SpecSummaryRowSchema, {
    productId,
    productName: product,
    specId,
    specName: spec,
    isDefault,
    quantities: Object.entries(quantities).map(([status, quantity]) =>
      create(StatusQuantitySchema, { status: Number(status) as S, quantity }),
    ),
  });
}

const ROWS = [
  row('p1', '白色戀人 18 枚入', 'c', '預設', { [S.ARRIVED_DOMESTIC]: 12, [S.DELIVERED]: 8 }, true),
  row('p2', 'HEATTECH 圓領長袖', 'm', '黑 M', { [S.ORDERED]: 6, [S.ARRIVED_OVERSEAS]: 4 }),
  row('p2', 'HEATTECH 圓領長袖', 'l', '黑 L', { [S.ARRIVED_OVERSEAS]: 3, [S.FAILED]: 1 }),
];

async function setup(rows = ROWS, status = LifecycleStatus.CLOSED) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(create(GroupBuySchema, { id: 'g1', effectiveStatus: status })),
    getSpecSummary: vi.fn().mockResolvedValue({ rows, buyerCount: 23 }),
    previewAdvance: vi.fn().mockResolvedValue({ allocations: [] }),
    advanceStatus: vi.fn().mockResolvedValue({ allocations: [] }),
  };
  TestBed.configureTestingModule({
    providers: [provideRouter([]), { provide: ManagerService, useValue: manager }],
  });
  const fixture = TestBed.createComponent(ProgressPageComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, manager };
}

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('ProgressPageComponent', () => {
  it('shows the figures, the overview and 整批推進', async () => {
    const { el } = await setup();
    const cards = Array.from(el.querySelectorAll('.card')).map((c) =>
      c.textContent?.replace(/\s+/g, ''),
    );
    // 訂購總數 counts every status, failures included.
    expect(cards).toEqual(['訂購人數23人', '訂購總數34件', '尚未下單0件', '已到國內、待發送12件']);
    expect(el.querySelector('[data-testid="batch-link"]')?.textContent?.trim()).toBe('整批推進');
    const groups = Array.from(el.querySelectorAll('tr.group')).map((g) =>
      g.textContent?.replace(/\s+/g, ''),
    );
    expect(groups).toEqual(['白色戀人18枚入共20件', 'HEATTECH圓領長袖共14件']);
    // The product row spans the whole table, so its total sits in no status column.
    expect(el.querySelector('tr.group th')?.getAttribute('colspan')).toBe('9');
    const tfoot = Array.from(el.querySelectorAll('tfoot td')).map((c) => c.textContent?.trim());
    expect(tfoot).toEqual(['34', '0', '6', '7', '0', '12', '8', '1']);
    // The failed tag uses the danger tone (frontend.md 狀態的顏色).
    expect(el.querySelector('tr:has(button) ui-tag.tone-danger')?.textContent?.trim()).toBe('1');
  });

  it('opens the single-spec panel beside the table', async () => {
    const { el, fixture } = await setup();
    expect(el.querySelector('app-spec-panel')).toBeNull();
    const rowButton = Array.from(el.querySelectorAll<HTMLButtonElement>('.row-btn')).find(
      (b) => b.textContent?.trim() === '黑 M',
    );
    if (!rowButton) throw new Error('no 黑 M row');
    rowButton.click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('aside app-spec-panel h3')?.textContent).toBe(
      'HEATTECH 圓領長袖・黑 M',
    );
    expect(rowButton.getAttribute('aria-pressed')).toBe('true');
  });

  it('moves the goods once when the confirm button is clicked twice', async () => {
    const { el, fixture, manager } = await setup();
    // After the move the goods are in the next status, so the panel would offer
    // to move them on again.
    manager.advanceStatus.mockImplementation(async () => {
      manager.getSpecSummary.mockResolvedValue({
        rows: [
          row('p2', 'HEATTECH 圓領長袖', 'm', '黑 M', { [S.ORDERED]: 6, [S.SHIPPED_OVERSEAS]: 4 }),
        ],
        buyerCount: 23,
      });
      return { allocations: [] };
    });
    const rowButton = () =>
      Array.from(el.querySelectorAll<HTMLButtonElement>('.row-btn')).find(
        (b) => b.textContent?.trim() === '黑 M',
      );
    const confirm = () =>
      Array.from(el.querySelectorAll<HTMLButtonElement>('app-spec-panel button')).find((b) =>
        b.textContent?.trim().startsWith('確認'),
      );
    const settle = async () => {
      fixture.detectChanges();
      await new Promise((resolve) => setTimeout(resolve, 20)); // the move, the re-read, the preview
      fixture.detectChanges();
    };
    rowButton()?.click();
    await settle();
    document.body.append(el); // focus needs the page in the document
    expect(confirm()?.textContent?.trim()).toBe('確認：4 件改為海外發送');
    confirm()?.click();
    await settle();
    confirm()?.click();
    await settle();

    expect(manager.advanceStatus).toHaveBeenCalledTimes(1);
    // Like the phone's sheet, the panel closes; the next move starts at the table.
    expect(el.querySelector('app-spec-panel')).toBeNull();
    expect(rowButton()?.getAttribute('aria-pressed')).toBe('false');
    expect(document.activeElement).toBe(rowButton());
    rowButton()?.click();
    await settle();
    expect(confirm()?.textContent?.trim()).toBe('確認：4 件改為國內抵達');
    expect(confirm()?.disabled).toBe(false);
  });

  it('hides 整批推進 when archived or nothing can move', async () => {
    const archived = await setup(ROWS, LifecycleStatus.ARCHIVED);
    expect(archived.el.querySelector('[data-testid="batch-link"]')).toBeNull();
    expect(archived.el.textContent).toContain('團購已封存，不能再推進。');
    TestBed.resetTestingModule();
    const done = await setup([row('p1', 'A', 'a', '預設', { [S.DELIVERED]: 2 }, true)]);
    expect(done.el.querySelector('[data-testid="batch-link"]')).toBeNull();
    expect(done.el.textContent).toContain('目前沒有可以推進的商品');
    TestBed.resetTestingModule();
    // Goods only in 國內抵達 count as nothing to move.
    const domestic = await setup([row('p1', 'A', 'a', '預設', { [S.ARRIVED_DOMESTIC]: 2 }, true)]);
    expect(domestic.el.querySelector('[data-testid="batch-link"]')).toBeNull();
    expect(domestic.el.textContent).toContain('目前沒有可以推進的商品');
  });

  it('groups consecutive specs of a product', () => {
    expect(groupRows(ROWS).map((g) => [g.product, g.total, g.rows.map((r) => r.spec)])).toEqual([
      ['白色戀人 18 枚入', 20, ['單一規格']],
      ['HEATTECH 圓領長袖', 14, ['黑 M', '黑 L']],
    ]);
  });
});
