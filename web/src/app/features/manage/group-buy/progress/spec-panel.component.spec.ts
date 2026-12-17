import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ErrorDetailSchema, UserRefSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  AllocationSchema,
  OrderItemStatus as S,
  SpecSummaryRowSchema,
  StatusQuantitySchema,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { PREVIEW_DELAY_MS, SpecPanelComponent } from './spec-panel.component';

/** The element, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value == null) throw new Error('missing element');
  return value;
}

const ROW = create(SpecSummaryRowSchema, {
  productId: 'p1',
  productName: 'HEATTECH 圓領長袖',
  specId: 'm',
  specName: '黑 M',
  quantities: [
    create(StatusQuantitySchema, { status: S.ORDERED, quantity: 6 }),
    create(StatusQuantitySchema, { status: S.ARRIVED_OVERSEAS, quantity: 4 }),
  ],
});

const ALLOCATIONS = [
  create(AllocationSchema, {
    specId: 'm',
    orderId: 'o1',
    user: create(UserRefSchema, { id: 'u1', displayName: '小明' }),
    quantity: 2,
    itemQuantity: 2,
  }),
];

@Component({
  imports: [SpecPanelComponent],
  template: `<app-spec-panel
    groupBuyId="g1"
    [row]="row()"
    [disabled]="disabled()"
    (moved)="moved = moved + 1"
    (stale)="stale = stale + 1"
  />`,
})
class HostComponent {
  readonly row = signal<SpecSummaryRow>(ROW);
  readonly disabled = signal(false);
  moved = 0;
  stale = 0;
}

function managerStub() {
  return {
    previewAdvance: vi.fn().mockResolvedValue({ allocations: ALLOCATIONS }),
    advanceStatus: vi.fn().mockResolvedValue({ allocations: ALLOCATIONS }),
    failSpecItems: vi.fn().mockResolvedValue({ allocations: ALLOCATIONS }),
  };
}

async function setup(manager = managerStub()) {
  TestBed.configureTestingModule({
    providers: [{ provide: ManagerService, useValue: manager }],
  });
  const fixture = TestBed.createComponent(HostComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  return { fixture, el, manager, host: fixture.componentInstance };
}

const input = (el: HTMLElement) => must(el.querySelector<HTMLInputElement>('ui-stepper input'));
const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
const type = (el: HTMLElement, value: string) => {
  const box = input(el);
  box.value = value;
  box.dispatchEvent(new Event('input'));
  box.dispatchEvent(new Event('change'));
  box.dispatchEvent(new Event('blur'));
};

afterEach(() => {
  vi.useRealTimers();
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('SpecPanelComponent', () => {
  it('starts on the latest status with all of it and previews it', async () => {
    const { el, manager } = await setup();
    // Default: 海外抵達 (the latest with goods) → 海外發送, all 4.
    expect(must(el.querySelector<HTMLSelectElement>('[data-testid="panel-from"]')).value).toBe(
      String(S.ARRIVED_OVERSEAS),
    );
    expect(input(el).value).toBe('4');
    expect(manager.previewAdvance).toHaveBeenCalledTimes(1);
    expect(manager.previewAdvance).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      fromStatus: S.ARRIVED_OVERSEAS,
      toStatus: S.SHIPPED_OVERSEAS,
      lines: [{ specId: 'm', quantity: 4 }],
    });
    expect(el.textContent).toContain('小明');
    expect(button(el, '確認：4 件改為海外發送')).toBeTruthy();
  });

  it('改數量後 300 毫秒呼叫一次預覽', async () => {
    const { el, fixture, manager } = await setup();
    vi.useFakeTimers();
    manager.previewAdvance.mockClear();
    type(el, '3');
    fixture.detectChanges();
    type(el, '2');
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(PREVIEW_DELAY_MS - 1);
    expect(manager.previewAdvance).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(manager.previewAdvance).toHaveBeenCalledTimes(1);
    expect(manager.previewAdvance.mock.calls[0][0].lines).toEqual([{ specId: 'm', quantity: 2 }]);
  });

  it('RPC 失敗時輸入還在', async () => {
    const manager = managerStub();
    const { el, fixture } = await setup(manager);
    vi.useFakeTimers();
    manager.previewAdvance.mockRejectedValue(new ConnectError('down', Code.Unavailable));
    type(el, '3');
    await vi.advanceTimersByTimeAsync(PREVIEW_DELAY_MS);
    fixture.detectChanges();
    expect(input(el).value).toBe('3');
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('連不上伺服器');

    manager.advanceStatus.mockRejectedValue(new ConnectError('closed', Code.FailedPrecondition));
    must(button(el, '確認：3 件改為海外發送')).click();
    await vi.advanceTimersByTimeAsync(0);
    fixture.detectChanges();
    expect(input(el).value).toBe('3');
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('closed');
  });

  it('moves the typed quantity and tells the page', async () => {
    const { el, fixture, manager, host } = await setup();
    must(button(el, '確認：4 件改為海外發送')).click();
    await fixture.whenStable();
    expect(manager.advanceStatus).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      fromStatus: S.ARRIVED_OVERSEAS,
      toStatus: S.SHIPPED_OVERSEAS,
      lines: [{ specId: 'm', quantity: 4 }],
    });
    expect(host.moved).toBe(1);
  });

  it('sends a move once, even when clicked again after the answer', async () => {
    const { el, fixture, manager, host } = await setup();
    type(el, '1');
    fixture.detectChanges();
    const go = must(button(el, '確認：1 件改為海外發送'));
    go.click();
    await fixture.whenStable();
    fixture.detectChanges();
    go.click();
    await fixture.whenStable();
    expect(manager.advanceStatus).toHaveBeenCalledTimes(1);
    expect(host.moved).toBe(1);
  });

  it('can be sent again after a failure', async () => {
    const manager = managerStub();
    manager.advanceStatus.mockRejectedValueOnce(new ConnectError('down', Code.Unavailable));
    const { el, fixture, host } = await setup(manager);
    const go = must(button(el, '確認：4 件改為海外發送'));
    go.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(host.moved).toBe(0);
    go.click();
    await fixture.whenStable();
    expect(manager.advanceStatus).toHaveBeenCalledTimes(2);
    expect(host.moved).toBe(1);
  });

  it('says which spec ran short and asks for a re-read', async () => {
    const manager = managerStub();
    manager.advanceStatus.mockRejectedValue(
      new ConnectError('short', Code.ResourceExhausted, undefined, [
        {
          desc: ErrorDetailSchema,
          value: { reason: 'QUANTITY_EXCEEDED', specId: 'm', remaining: 1 },
        },
      ]),
    );
    const { el, fixture, host } = await setup(manager);
    must(button(el, '確認：4 件改為海外發送')).click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(host.stale).toBe(1);
    expect(host.moved).toBe(0);
    expect(el.querySelector('[role="alert"]')?.textContent).toContain(
      '「HEATTECH 圓領長袖・黑 M」的數量已經變了，現在只有 1 件',
    );
  });

  it('改為標記失敗 previews failures, then asks once more before FailSpecItems', async () => {
    const { el, fixture, manager, host } = await setup();
    must(button(el, '改為標記失敗')).click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.previewAdvance).toHaveBeenLastCalledWith(
      expect.objectContaining({ toStatus: S.FAILED }),
    );
    const go = must(button(el, '確認：4 件標記為失敗'));
    expect(go.classList.toString()).toContain('danger');
    go.click();
    fixture.detectChanges();
    expect(manager.failSpecItems).not.toHaveBeenCalled();
    const dialog = must(document.querySelector('ui-confirm-dialog'));
    expect(dialog.textContent).toContain('不能復原');
    must(button(dialog, '標記 4 件失敗')).click();
    await fixture.whenStable();
    expect(manager.failSpecItems).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      fromStatus: S.ARRIVED_OVERSEAS,
      lines: [{ specId: 'm', quantity: 4 }],
    });
    expect(host.moved).toBe(1);
  });

  it('keeps 從, 到 and the typed quantity across a re-read of the same spec', async () => {
    const { el, fixture, host } = await setup();
    const from = el.querySelector<HTMLSelectElement>('[data-testid="panel-from"]');
    if (!from) throw new Error('no 從');
    from.value = String(S.ORDERED);
    from.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    must(button(el, '改為標記失敗')).click();
    fixture.detectChanges();
    type(el, '5');
    fixture.detectChanges();
    // The overview is read again: 下單完成 now has 3.
    host.row.set(
      create(SpecSummaryRowSchema, {
        ...ROW,
        quantities: [
          create(StatusQuantitySchema, { status: S.ORDERED, quantity: 3 }),
          create(StatusQuantitySchema, { status: S.ARRIVED_OVERSEAS, quantity: 4 }),
        ],
      }),
    );
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(from.value).toBe(String(S.ORDERED));
    expect(input(el).value).toBe('3');
    expect(button(el, '確認：3 件標記為失敗')).toBeTruthy();
  });

  it('closes the 失敗 dialog when the server says the numbers are old', async () => {
    const manager = managerStub();
    manager.failSpecItems.mockRejectedValue(
      new ConnectError('short', Code.ResourceExhausted, undefined, [
        {
          desc: ErrorDetailSchema,
          value: { reason: 'QUANTITY_EXCEEDED', specId: 'm', remaining: 2 },
        },
      ]),
    );
    const { el, fixture, host } = await setup(manager);
    must(button(el, '改為標記失敗')).click();
    fixture.detectChanges();
    must(button(el, '確認：4 件標記為失敗')).click();
    fixture.detectChanges();
    must(button(must(document.querySelector('ui-confirm-dialog')), '標記 4 件失敗')).click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(document.querySelector('ui-confirm-dialog')).toBeNull();
    expect(host.moved).toBe(0);
    expect(host.stale).toBe(1);
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('現在只有 2 件');
  });

  it('starts over for another spec, and a new 從 prefills all of it with the next 到', async () => {
    const { el, fixture, host } = await setup();
    const from = must(el.querySelector<HTMLSelectElement>('[data-testid="panel-from"]'));
    const to = must(el.querySelector<HTMLSelectElement>('[data-testid="panel-to"]'));
    type(el, '1');
    fixture.detectChanges();
    from.value = String(S.ORDERED);
    from.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(input(el).value).toBe('6');
    expect(to.value).toBe(String(S.ARRIVED_OVERSEAS));

    type(el, '2');
    host.row.set(
      create(SpecSummaryRowSchema, {
        ...ROW,
        specId: 'l',
        specName: '黑 L',
        quantities: [
          create(StatusQuantitySchema, { status: S.ORDERED, quantity: 5 }),
          create(StatusQuantitySchema, { status: S.SHIPPED_OVERSEAS, quantity: 2 }),
        ],
      }),
    );
    fixture.detectChanges();
    expect(from.value).toBe(String(S.SHIPPED_OVERSEAS));
    expect(to.value).toBe(String(S.ARRIVED_DOMESTIC));
    expect(input(el).value).toBe('2');
  });

  it('previews nothing and offers no move when disabled (archived)', async () => {
    TestBed.configureTestingModule({
      providers: [{ provide: ManagerService, useValue: managerStub() }],
    });
    const manager = TestBed.inject(ManagerService) as unknown as ReturnType<typeof managerStub>;
    const fixture = TestBed.createComponent(HostComponent);
    fixture.componentInstance.disabled.set(true);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(manager.previewAdvance).not.toHaveBeenCalled();
    expect(el.textContent).toContain('團購已封存，不能再推進。');
    expect(button(el, '確認：4 件改為海外發送')).toBeUndefined();
  });

  it('still marks failures for a spec whose goods are only in 國內抵達', async () => {
    const { el, fixture, host, manager } = await setup();
    host.row.set(
      create(SpecSummaryRowSchema, {
        ...ROW,
        specId: 'd',
        quantities: [create(StatusQuantitySchema, { status: S.ARRIVED_DOMESTIC, quantity: 2 })],
      }),
    );
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(must(el.querySelector<HTMLSelectElement>('[data-testid="panel-from"]')).value).toBe(
      String(S.ARRIVED_DOMESTIC),
    );
    expect(button(el, '確認：2 件標記為失敗')).toBeTruthy();
    expect(manager.previewAdvance).toHaveBeenLastCalledWith(
      expect.objectContaining({ fromStatus: S.ARRIVED_DOMESTIC, toStatus: S.FAILED }),
    );
  });
});
