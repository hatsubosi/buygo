import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Code, ConnectError } from '@connectrpc/connect';
import {
  ErrorDetailSchema,
  LifecycleStatus,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  AllocationSchema,
  GroupBuySchema,
  OrderItemStatus as S,
  SpecSummaryRowSchema,
  StatusQuantitySchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { ProgressBatchComponent } from './progress-batch.component';
import { PREVIEW_DELAY_MS } from './spec-panel.component';

/** The element, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value == null) throw new Error('missing element');
  return value;
}

function row(
  specId: string,
  spec: string,
  quantities: Partial<Record<S, number>>,
  isDefault = false,
) {
  return create(SpecSummaryRowSchema, {
    productId: isDefault ? 'p-' + specId : 'p-heat',
    productName: isDefault ? '白色戀人' : 'HEATTECH',
    specId,
    specName: spec,
    isDefault,
    quantities: Object.entries(quantities).map(([status, quantity]) =>
      create(StatusQuantitySchema, { status: Number(status) as S, quantity }),
    ),
  });
}

const ROWS = [
  row('cookie', '預設', { [S.SHIPPED_OVERSEAS]: 5 }, true),
  row('m', '灰 M', { [S.SHIPPED_OVERSEAS]: 8, [S.ORDERED]: 2 }),
  row('l', '灰 L', { [S.SHIPPED_OVERSEAS]: 6 }),
  row('s', '灰 S', { [S.ARRIVED_DOMESTIC]: 3 }),
];

const user = (name: string) => create(UserRefSchema, { id: name, displayName: name });

function managerStub(rows = ROWS) {
  return {
    frameFailure: signal(''),
    reopenFrame: vi.fn(),
    groupBuy: signal(null),
    getSpecSummary: vi.fn().mockResolvedValue({ rows, buyerCount: 3 }),
    previewAdvance: vi.fn().mockResolvedValue({
      allocations: [
        create(AllocationSchema, {
          specId: 'm',
          orderId: 'o1',
          user: user('小明'),
          quantity: 2,
          itemQuantity: 2,
        }),
        create(AllocationSchema, {
          specId: 'm',
          orderId: 'o2',
          user: user('阿華'),
          quantity: 0,
          itemQuantity: 6,
        }),
        create(AllocationSchema, {
          specId: 'l',
          orderId: 'o1',
          user: user('小明'),
          quantity: 6,
          itemQuantity: 6,
        }),
      ],
    }),
    advanceStatus: vi.fn().mockResolvedValue({ allocations: [] }),
    failSpecItems: vi.fn().mockResolvedValue({ allocations: [] }),
  };
}

/** The page with 海外發送 pressed as the start (its goods then go to 國內抵達); `null` presses nothing. */
async function setup(manager = managerStub(), from: S | null = S.SHIPPED_OVERSEAS) {
  TestBed.configureTestingModule({
    providers: [provideRouter([]), { provide: ManagerService, useValue: manager }],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(ProgressBatchComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  if (from !== null) {
    stop(el, from).click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  }
  return { fixture, el, manager, navigate };
}

/** A stop of the route. */
const stop = (el: HTMLElement, status: S) =>
  must(el.querySelector<HTMLButtonElement>(`app-move-pick .rail [data-status="${status}"]`));
/** The 改成 buttons. */
const targets = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('app-move-pick .seg button'));
const say = (el: HTMLElement) =>
  el.querySelector('[data-testid="move-say"]')?.textContent?.replace(/\s+/g, ' ').trim();
const item = (el: HTMLElement, spec: string) =>
  must(el.querySelector<HTMLElement>(`[data-spec="${spec}"]`));
const qty = (el: HTMLElement, spec: string) =>
  must(item(el, spec).querySelector<HTMLInputElement>('input[type="number"]'));
const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
const confirmButton = (el: HTMLElement) =>
  must(el.querySelector<HTMLButtonElement>('[data-testid="batch-confirm"]'));

function changeTo(el: HTMLElement, to: S) {
  must(el.querySelector<HTMLButtonElement>(`app-move-pick .seg [data-to="${to}"]`)).click();
}

function typeQty(el: HTMLElement, spec: string, value: string) {
  const i = qty(el, spec);
  i.value = value;
  i.dispatchEvent(new Event('input'));
}

afterEach(() => {
  vi.useRealTimers();
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('ProgressBatchComponent', () => {
  it('chooses nothing on entry: the route shows what is where and asks for a start', async () => {
    const { el, manager } = await setup(managerStub(), null);
    expect(say(el)).toBe('先點有貨的那個狀態');
    expect(
      Array.from(el.querySelectorAll<HTMLButtonElement>('app-move-pick .rail button')).map(
        (b) => `${b.getAttribute('aria-label')}${b.disabled ? '（不能按）' : ''}`,
      ),
    ).toEqual([
      '未下單，0 件（不能按）',
      '改成起點：下單完成，2 件',
      '海外抵達，0 件（不能按）',
      '改成起點：海外發送，19 件',
      '改成起點：國內抵達，3 件',
      '發送完成，0 件（不能按）',
    ]);
    expect(targets(el)).toEqual([]);
    expect(el.querySelector('[data-testid="batch-table"]')?.textContent).toContain(
      '選了起點之後，這裡列出停在那個狀態的規格。',
    );
    expect(el.querySelectorAll('[data-spec]').length).toBe(0);
    expect(confirmButton(el).disabled).toBe(true);
    expect(confirmButton(el).textContent?.trim()).toBe('先選起點與終點');
    expect(manager.previewAdvance).not.toHaveBeenCalled();
  });

  it('ticks every spec of the pressed start in full, going to the next status', async () => {
    const { el, manager } = await setup();
    expect(stop(el, S.SHIPPED_OVERSEAS).getAttribute('aria-label')).toBe('起點：海外發送，19 件');
    expect(stop(el, S.ARRIVED_DOMESTIC).getAttribute('aria-label')).toBe('終點：國內抵達，3 件');
    expect(say(el)).toBe('把 海外發送 的 19 件，改成 國內抵達');
    expect(
      targets(el).map(
        (b) => `${b.textContent?.trim()}${b.getAttribute('aria-pressed') === 'true' ? '＊' : ''}`,
      ),
    ).toEqual(['國內抵達＊', '失敗']);
    const table = must(el.querySelector('[data-testid="batch-table"]'));
    expect(table.querySelector('h3')?.textContent).toBe('停在海外發送的規格');
    expect(table.textContent).toContain('已全選，到貨不齊的再改數量');
    expect(
      Array.from(el.querySelectorAll('[data-spec]')).map((t) => t.getAttribute('data-spec')),
    ).toEqual(['cookie', 'm', 'l']);
    // A product without variants shows only its name, controls included.
    expect(item(el, 'cookie').querySelector('[data-testid="spec-name"]')).toBeNull();
    expect(item(el, 'm').querySelector('[data-testid="spec-name"]')?.textContent).toBe('灰 M');
    expect(
      item(el, 'cookie').querySelector('input[type="checkbox"]')?.getAttribute('aria-label'),
    ).toBe('選取 白色戀人');
    expect(qty(el, 'cookie').getAttribute('aria-label')).toBe('推進件數 白色戀人');
    expect(qty(el, 'm').getAttribute('aria-label')).toBe('推進件數 HEATTECH・灰 M');
    expect(qty(el, 'm').value).toBe('8');
    expect(manager.previewAdvance).toHaveBeenCalledTimes(1);
    expect(manager.previewAdvance.mock.calls[0][0].lines).toEqual([
      { specId: 'cookie', quantity: 5 },
      { specId: 'm', quantity: 8 },
      { specId: 'l', quantity: 6 },
    ]);
    expect(confirmButton(el).textContent?.trim()).toBe('確認：19 件改為國內抵達');
  });

  it('確認時只送出勾選而且數量大於 0 的列', async () => {
    const { el, fixture, manager, navigate } = await setup();
    vi.useFakeTimers();
    must(item(el, 'cookie').querySelector<HTMLInputElement>('input[type="checkbox"]')).click();
    typeQty(el, 'm', '2');
    typeQty(el, 'l', '0');
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(PREVIEW_DELAY_MS);
    fixture.detectChanges();
    // One preview for the burst of changes, with only what will be sent.
    expect(manager.previewAdvance).toHaveBeenCalledTimes(2);
    expect(manager.previewAdvance.mock.calls[1][0].lines).toEqual([{ specId: 'm', quantity: 2 }]);
    // The changed row is amber with its allocation list underneath.
    expect(item(el, 'm').classList).toContain('is-changed');
    expect(item(el, 'm').querySelector('app-allocation-list')?.textContent).toContain('還沒輪到');
    expect(must(el.querySelector('aside')).textContent).toContain('2 件');
    confirmButton(el).click();
    await vi.advanceTimersByTimeAsync(0);
    expect(manager.advanceStatus).toHaveBeenCalledWith({
      groupBuyId: '',
      fromStatus: S.SHIPPED_OVERSEAS,
      toStatus: S.ARRIVED_DOMESTIC,
      lines: [{ specId: 'm', quantity: 2 }],
    });
    expect(navigate).toHaveBeenCalled();
  });

  it('dims the old allocation until the new one comes, and never drops 影響 to 0', async () => {
    const { el, fixture, manager } = await setup();
    const people = () => el.querySelector('[data-testid="sum-people"]')?.textContent?.trim();
    const list = () => item(el, 'm').querySelector('app-allocation-list');
    await fixture.whenStable();
    fixture.detectChanges();
    expect(people()).toBe('1 人');
    vi.useFakeTimers();
    let answer: (v: unknown) => void = () => undefined;
    manager.previewAdvance.mockReturnValueOnce(new Promise((r) => (answer = r)));
    typeQty(el, 'm', '2');
    fixture.detectChanges();
    expect(list()?.classList).toContain('is-old');
    expect(list()?.textContent).toContain('重新計算中');
    expect(list()?.textContent).toContain('小明');
    await vi.advanceTimersByTimeAsync(PREVIEW_DELAY_MS);
    fixture.detectChanges();
    expect(list()?.classList).toContain('is-old');
    expect(people()).toBe('1 人');
    answer({
      allocations: ['o1', 'o2'].map((orderId) =>
        create(AllocationSchema, {
          specId: 'm',
          orderId,
          user: user('阿華'),
          quantity: 1,
          itemQuantity: 1,
        }),
      ),
    });
    await vi.advanceTimersByTimeAsync(0);
    fixture.detectChanges();
    expect(list()?.classList).not.toContain('is-old');
    expect(list()?.textContent).not.toContain('重新計算中');
    expect(people()).toBe('2 人');
  });

  it('keeps the allocation in place while the number is emptied to type another', async () => {
    const { el, fixture, manager } = await setup();
    const people = () => el.querySelector('[data-testid="sum-people"]')?.textContent?.trim();
    const list = () => item(el, 'm').querySelector('app-allocation-list');
    // Only m moves, so an empty number leaves nothing to preview.
    for (const s of ['cookie', 'l'])
      must(item(el, s).querySelector<HTMLInputElement>('input[type="checkbox"]')).click();
    vi.useFakeTimers();
    qty(el, 'm').dispatchEvent(new Event('focus'));
    typeQty(el, 'm', '');
    fixture.detectChanges();
    await vi.advanceTimersByTimeAsync(PREVIEW_DELAY_MS);
    fixture.detectChanges();
    expect(qty(el, 'm').value).toBe('');
    expect(list()?.textContent).toContain('小明');
    expect(list()?.textContent).toContain('還沒填數量');
    expect(people()).toBe('1 人');
    expect(confirmButton(el).disabled).toBe(true);
    expect(manager.previewAdvance).toHaveBeenCalledTimes(1);
    // Left empty it is 0 goods: nobody is affected, and the rows stay where they are.
    qty(el, 'm').dispatchEvent(new Event('blur'));
    fixture.detectChanges();
    expect(people()).toBe('0 人');
    expect(list()).not.toBeNull();
  });

  it('turns off confirm when every row is 0', async () => {
    const { el, fixture } = await setup();
    for (const s of ['cookie', 'm', 'l']) typeQty(el, s, '0');
    fixture.detectChanges();
    expect(confirmButton(el).disabled).toBe(true);
  });

  it('leaves the placing of its bottom bar to the shared one, the button over the small print', async () => {
    const { el } = await setup();
    const bar = confirmButton(el).parentElement as HTMLElement;
    expect(bar.tagName).toBe('FOOTER');
    expect(bar.classList).toContain('ui-bottom-bar--column');
    // In the side column of a wide screen the button still fills the width.
    expect(confirmButton(el).classList).toContain('ui-btn--wide');
  });

  it('keeps the old number when a fraction or an exponent is typed', async () => {
    const { el, fixture } = await setup();
    for (const typed of ['1.5', '1e3']) {
      typeQty(el, 'm', typed);
      fixture.detectChanges();
      expect(qty(el, 'm').value).toBe('8');
    }
  });

  it('keeps quantities within what the spec has', async () => {
    const { el, fixture } = await setup();
    typeQty(el, 'l', '99');
    fixture.detectChanges();
    expect(qty(el, 'l').value).toBe('6');
  });

  it('選失敗時呼叫 FailSpecItems', async () => {
    const { el, fixture, manager, navigate } = await setup();
    changeTo(el, S.FAILED);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.previewAdvance).toHaveBeenLastCalledWith(
      expect.objectContaining({ fromStatus: S.SHIPPED_OVERSEAS, toStatus: S.FAILED }),
    );
    const go = confirmButton(el);
    expect(go.textContent?.trim()).toBe('確認：19 件標為失敗');
    expect(go.classList).toContain('ui-btn--danger');
    go.click();
    fixture.detectChanges();
    expect(manager.failSpecItems).not.toHaveBeenCalled();
    const dialog = must(document.querySelector('ui-confirm-dialog'));
    expect(dialog.textContent).toContain('不能復原');
    must(button(dialog, '標記 19 件失敗')).click();
    await fixture.whenStable();
    expect(manager.advanceStatus).not.toHaveBeenCalled();
    expect(manager.failSpecItems).toHaveBeenCalledWith({
      groupBuyId: '',
      fromStatus: S.SHIPPED_OVERSEAS,
      lines: [
        { specId: 'cookie', quantity: 5 },
        { specId: 'm', quantity: 8 },
        { specId: 'l', quantity: 6 },
      ],
    });
    expect(navigate).toHaveBeenCalled();
  });

  it('from 國內抵達 offers only 失敗 and chooses nothing; a new start refills the rows', async () => {
    const { el, fixture, manager } = await setup();
    manager.previewAdvance.mockClear();
    stop(el, S.ARRIVED_DOMESTIC).click();
    fixture.detectChanges();
    expect(
      targets(el).map((b) => `${b.textContent?.trim()} ${b.getAttribute('aria-pressed')}`),
    ).toEqual(['失敗 false']);
    expect(say(el)).toBe('國內抵達的貨要到「訂單」裡交給人，這裡只能改成失敗');
    expect(
      Array.from(el.querySelectorAll('[data-spec]')).map((t) => t.getAttribute('data-spec')),
    ).toEqual(['s']);
    expect(qty(el, 's').value).toBe('3');
    // No move is chosen yet: nothing to preview or send, even with a number changed.
    typeQty(el, 's', '1');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(item(el, 's').querySelector('app-allocation-list')).toBeNull();
    expect(confirmButton(el).disabled).toBe(true);
    expect(confirmButton(el).textContent?.trim()).toBe('先選起點與終點');
    confirmButton(el).click();
    expect(manager.previewAdvance).not.toHaveBeenCalled();
    changeTo(el, S.FAILED);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.previewAdvance).toHaveBeenLastCalledWith({
      groupBuyId: '',
      fromStatus: S.ARRIVED_DOMESTIC,
      toStatus: S.FAILED,
      lines: [{ specId: 's', quantity: 1 }],
    });
    expect(confirmButton(el).textContent?.trim()).toBe('確認：1 件標為失敗');
    expect(item(el, 's').textContent).toContain('只標 1 件，從最晚下單的開始');
  });

  it('jumps a stop when a later one is chosen in 改成 or pressed on the route', async () => {
    const { el, fixture, manager } = await setup(managerStub(), S.ORDERED);
    expect(say(el)).toBe('把 下單完成 的 2 件，改成 海外抵達');
    expect(targets(el).map((b) => b.textContent?.trim())).toEqual([
      '海外抵達',
      '海外發送',
      '國內抵達',
      '失敗',
    ]);
    changeTo(el, S.ARRIVED_DOMESTIC);
    fixture.detectChanges();
    await fixture.whenStable();
    expect(manager.previewAdvance).toHaveBeenLastCalledWith({
      groupBuyId: '',
      fromStatus: S.ORDERED,
      toStatus: S.ARRIVED_DOMESTIC,
      lines: [{ specId: 'm', quantity: 2 }],
    });
    // 海外抵達 holds nothing, so pressing it on the route makes it the end.
    stop(el, S.ARRIVED_OVERSEAS).click();
    fixture.detectChanges();
    expect(say(el)).toBe('把 下單完成 的 2 件，改成 海外抵達');
    confirmButton(el).click();
    await fixture.whenStable();
    expect(manager.advanceStatus).toHaveBeenCalledWith({
      groupBuyId: '',
      fromStatus: S.ORDERED,
      toStatus: S.ARRIVED_OVERSEAS,
      lines: [{ specId: 'm', quantity: 2 }],
    });
  });

  it('turns the route off when goods are only in 國內抵達', async () => {
    const { el, manager } = await setup(
      managerStub([row('x', '黑', { [S.ARRIVED_DOMESTIC]: 4, [S.DELIVERED]: 1 })]),
      null,
    );
    expect(
      Array.from(el.querySelectorAll<HTMLButtonElement>('app-move-pick button')).every(
        (b) => b.disabled,
      ),
    ).toBe(true);
    expect(say(el)).toBe('目前沒有可以推進的商品');
    expect(el.querySelector('[data-testid="batch-table"]')).toBeNull();
    expect(el.querySelector('[data-testid="batch-confirm"]')).toBeNull();
    expect(manager.previewAdvance).not.toHaveBeenCalled();
  });

  it('turns the route off when nothing can move', async () => {
    const { el } = await setup(
      managerStub([row('x', '黑', { [S.DELIVERED]: 4, [S.FAILED]: 1 })]),
      null,
    );
    expect(
      Array.from(el.querySelectorAll<HTMLButtonElement>('app-move-pick button')).every(
        (b) => b.disabled,
      ),
    ).toBe(true);
    expect(say(el)).toBe('目前沒有可以推進的商品');
  });

  it('keeps the other rows’ cuts when one spec ran short', async () => {
    const manager = managerStub();
    const short = new ConnectError('short', Code.ResourceExhausted, undefined, [
      {
        desc: ErrorDetailSchema,
        value: { reason: 'QUANTITY_EXCEEDED', specId: 'l', remaining: 4 },
      },
    ]);
    manager.advanceStatus.mockRejectedValue(short);
    const { el, fixture } = await setup(manager);
    typeQty(el, 'm', '3');
    fixture.detectChanges();
    manager.getSpecSummary.mockResolvedValue({
      rows: [ROWS[0], ROWS[1], row('l', '灰 L', { [S.SHIPPED_OVERSEAS]: 4 }), ROWS[3]],
      buyerCount: 3,
    });
    confirmButton(el).click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(qty(el, 'm').value).toBe('3');
    expect(qty(el, 'l').value).toBe('4');
    expect(el.querySelector('[role="alert"]')?.textContent).toContain(
      '「HEATTECH・灰 L」的數量已經變了，現在只有 4 件',
    );
    expect(confirmButton(el).textContent?.trim()).toBe('確認：12 件改為國內抵達');
  });

  it('closes the 失敗 dialog on QUANTITY_EXCEEDED and shows why on the page', async () => {
    const manager = managerStub();
    manager.failSpecItems.mockRejectedValue(
      new ConnectError('short', Code.ResourceExhausted, undefined, [
        {
          desc: ErrorDetailSchema,
          value: { reason: 'QUANTITY_EXCEEDED', specId: 'l', remaining: 4 },
        },
      ]),
    );
    const { el, fixture, navigate } = await setup(manager);
    changeTo(el, S.FAILED);
    fixture.detectChanges();
    confirmButton(el).click();
    fixture.detectChanges();
    must(button(must(document.querySelector('ui-confirm-dialog')), '標記 19 件失敗')).click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(document.querySelector('ui-confirm-dialog')).toBeNull();
    expect(navigate).not.toHaveBeenCalled();
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('現在只有 4 件');
  });

  it('locks every control of an archived group buy and previews nothing', async () => {
    const manager = managerStub();
    manager.groupBuy = signal(
      create(GroupBuySchema, { id: 'g1', effectiveStatus: LifecycleStatus.ARCHIVED }),
    ) as never;
    const { el } = await setup(manager, null);
    expect(el.textContent).toContain('團購已封存，不能再推進。');
    // The route still says what is where, but no start can be pressed, so no spec is listed.
    const stops = Array.from(el.querySelectorAll<HTMLButtonElement>('app-move-pick .rail button'));
    expect(stops.length).toBe(6);
    expect(stops.every((b) => b.disabled)).toBe(true);
    expect(el.querySelectorAll('input').length).toBe(0);
    expect(el.querySelector('[data-testid="batch-confirm"]')).toBeNull();
    expect(manager.previewAdvance).not.toHaveBeenCalled();
  });
});

describe('a bundle on 整批推進', () => {
  const piece = () => {
    const r = row('a', 'A 款', { [S.SHIPPED_OVERSEAS]: 4 });
    r.bundle = true;
    return r;
  };
  const box = (el: HTMLElement) =>
    must(el.querySelector<HTMLInputElement>('[data-spec="a"] input[type="checkbox"]'));

  it('lists its piece unticked and unable to be ticked, out of the counts', async () => {
    const t = await setup(managerStub([...ROWS, piece()]));
    expect(box(t.el).checked).toBe(false);
    expect(box(t.el).disabled).toBe(true);
    expect(t.el.querySelector('[data-spec="a"]')?.textContent).toContain('套組要整套處理');
    const controls = t.el.querySelectorAll<HTMLInputElement>('[data-spec="a"] input');
    expect(controls).toHaveLength(2);
    for (const control of controls) {
      expect(control.disabled).toBe(true);
      const why = control.getAttribute('aria-describedby');
      expect(t.el.querySelector(`#${why}`)?.textContent?.trim()).toBe('套組要整套處理');
    }
    expect(stop(t.el, S.SHIPPED_OVERSEAS).querySelector('b')?.dataset['count']).toBe('19');
    expect(t.el.querySelector('[data-testid="sum-moved"]')?.textContent).toBe('19 件');
  });

  it('stays unticked through 全選 and is not sent', async () => {
    const t = await setup(managerStub([...ROWS, piece()]));
    const all = must(t.el.querySelector<HTMLInputElement>('input[aria-label="全選"]'));
    expect(all.checked).toBe(true);
    for (const checked of [false, true]) {
      all.checked = checked;
      all.dispatchEvent(new Event('change'));
      t.fixture.detectChanges();
    }
    expect(box(t.el).checked).toBe(false);
    expect(all.checked).toBe(true);
    must(t.el.querySelector<HTMLButtonElement>('[data-testid="batch-confirm"]')).click();
    await t.fixture.whenStable();
    const sent = t.manager.advanceStatus.mock.calls[0][0].lines;
    expect(sent.map((l: { specId: string }) => l.specId)).toEqual(['cookie', 'm', 'l']);
  });
});
