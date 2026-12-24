import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderItemStatus as S,
  SpecSummaryRowSchema,
  StatusQuantitySchema,
  TrackingNumberSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { Busy } from '../../../../core/layout/busy';
import { Viewport } from '../../../../core/layout/viewport';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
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

const tn = (id: string, number: string, note = '') =>
  create(TrackingNumberSchema, { id, number, note });

const ROWS = [
  row('p1', '白色戀人 18 枚入', 'c', '預設', { [S.ARRIVED_DOMESTIC]: 12, [S.DELIVERED]: 8 }, true),
  row('p2', 'HEATTECH 圓領長袖', 'm', '黑 M', { [S.ORDERED]: 6, [S.ARRIVED_OVERSEAS]: 4 }),
  row('p2', 'HEATTECH 圓領長袖', 'l', '黑 L', { [S.ARRIVED_OVERSEAS]: 3, [S.FAILED]: 1 }),
];

async function setup(
  rows = ROWS,
  status = LifecycleStatus.CLOSED,
  overseasTrackingNumbers: ReturnType<typeof tn>[] = [],
  /** The `:id` of the page's route; none when the test does not care. */
  routeId = '',
  wide = true,
) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(create(GroupBuySchema, { id: 'g1', effectiveStatus: status })),
    getSpecSummary: vi.fn().mockResolvedValue({ rows, buyerCount: 23, overseasTrackingNumbers }),
    addTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t9', 'JP999', '空運')] }),
    previewAdvance: vi.fn().mockResolvedValue({ allocations: [] }),
    advanceStatus: vi.fn().mockResolvedValue({ allocations: [] }),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: Viewport, useValue: { wide: signal(wide), calm: signal(false) } },
      { provide: ManagerService, useValue: manager },
      {
        provide: GroupBuyService,
        useValue: {
          getGroupBuy: vi.fn(async () => ({ products: [] })),
          listBundles: vi.fn(async () => []),
        },
      },
      { provide: FavoritesService, useValue: {} },
      ...(routeId
        ? [
            {
              provide: ActivatedRoute,
              useValue: {
                snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: routeId }) }] },
              },
            },
          ]
        : []),
    ],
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
    const cards = Array.from(el.querySelectorAll('dl > div')).map((c) =>
      c.textContent?.replace(/\s+/g, ''),
    );
    // 訂購總數 counts every status, failures included.
    expect(cards).toEqual(['訂購人數23人', '訂購總數34件', '未下單0件', '國內抵達，可以出貨12件']);
    expect(el.querySelector('[data-testid="batch-link"]')?.textContent?.trim()).toBe('整批推進');
    const groups = Array.from(el.querySelectorAll('tbody th[scope="colgroup"]')).map((g) =>
      g.textContent?.replace(/\s+/g, ''),
    );
    expect(groups).toEqual(['白色戀人18枚入共20件', 'HEATTECH圓領長袖共14件']);
    // The product row spans the whole table, so its total sits in no status column.
    expect(el.querySelector('tbody th[scope="colgroup"]')?.getAttribute('colspan')).toBe('9');
    const tfoot = Array.from(el.querySelectorAll('tfoot td')).map((c) => c.textContent?.trim());
    expect(tfoot).toEqual(['34', '0', '6', '7', '0', '12', '8', '1']);
    // The failed tag uses the danger tone (frontend.md 狀態的顏色).
    expect(el.querySelector('tr:has(button) ui-tag.tone-danger')?.textContent?.trim()).toBe('1');
  });

  it('keeps the rows on screen while they are read again, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, fixture, manager } = await setup();
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: { rows: typeof ROWS; buyerCount: number }) => void;
    manager.getSpecSummary.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    const again = fixture.componentInstance.load();
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('[data-testid="progress-table"]')).not.toBeNull();
    expect(
      el.querySelector('[data-testid="progress-table"]')?.closest('.ui-reread'),
    ).not.toBeNull();
    expect(el.querySelector('[data-testid="progress-cards"] .ui-reread')).not.toBeNull();
    answer({ rows: ROWS, buyerCount: 23 });
    await again;
    reread.mockRestore();
  });

  it('opens the single-spec panel beside the table', async () => {
    const { el, fixture } = await setup();
    expect(el.querySelector('app-spec-panel')).toBeNull();
    const rowButton = Array.from(
      el.querySelectorAll<HTMLButtonElement>('th[scope="row"] button'),
    ).find((b) => b.textContent?.trim() === '黑 M');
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

  it('opens the panel on the status whose number is pressed', async () => {
    const { el, fixture, manager } = await setup();
    expect(el.querySelector('aside')?.textContent).toContain(
      '點一個數字，推進那個規格在那個狀態的貨。',
    );
    const numbers = () =>
      Array.from(el.querySelectorAll<HTMLButtonElement>('td button.num')).map((b) =>
        b.getAttribute('aria-label'),
      );
    // 發送完成 and 失敗 hold goods that go nowhere: their numbers are not buttons.
    expect(numbers()).toEqual([
      '推進 白色戀人 18 枚入 在國內抵達的 12 件',
      '推進 HEATTECH 圓領長袖・黑 M 在下單完成的 6 件',
      '推進 HEATTECH 圓領長袖・黑 M 在海外抵達的 4 件',
      '推進 HEATTECH 圓領長袖・黑 L 在海外抵達的 3 件',
    ]);
    const say = () =>
      el.querySelector('aside [data-testid="move-say"]')?.textContent?.replace(/\s+/g, ' ').trim();
    const press = async (label: string) => {
      const b = el.querySelector<HTMLButtonElement>(`td button.num[aria-label="${label}"]`);
      if (!b) throw new Error(`no number: ${label}`);
      b.click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();
    };
    // Not the status the panel would pick itself (海外抵達, the latest with goods).
    await press('推進 HEATTECH 圓領長袖・黑 M 在下單完成的 6 件');
    expect(el.querySelector('aside app-spec-panel h3')?.textContent).toBe(
      'HEATTECH 圓領長袖・黑 M',
    );
    expect(el.querySelector('tr.is-selected th[scope="row"]')?.textContent?.trim()).toBe('黑 M');
    expect(say()).toBe('把 下單完成 的 6 件，改成 海外抵達');
    expect(manager.previewAdvance).toHaveBeenLastCalledWith({
      groupBuyId: '',
      fromStatus: S.ORDERED,
      toStatus: S.ARRIVED_OVERSEAS,
      lines: [{ specId: 'm', quantity: 6 }],
    });
    await press('推進 HEATTECH 圓領長袖・黑 M 在海外抵達的 4 件');
    expect(say()).toBe('把 海外抵達 的 4 件，改成 海外發送');
    // 國內抵達 goes nowhere from here but to 失敗, which is not chosen for you.
    await press('推進 白色戀人 18 枚入 在國內抵達的 12 件');
    expect(say()).toBe('國內抵達的貨要到「訂單」裡交給人，這裡只能改成失敗');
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
      Array.from(el.querySelectorAll<HTMLButtonElement>('th[scope="row"] button')).find(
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

  it('lists on a phone only the specs somebody ordered, until the rest is asked for', async () => {
    const { el, fixture } = await setup([
      ...ROWS,
      row('p2', 'HEATTECH 圓領長袖', 'x', '黑 XL', {}),
      row('p3', '抹茶巧克力', 'z', '預設', {}, true),
    ]);
    const list = el.querySelector('[data-testid="progress-cards"]') as HTMLElement;
    const names = () =>
      Array.from(list.querySelectorAll('section'), (g) => [
        g.querySelector('h3')?.textContent?.replace(/\s+/g, ''),
        Array.from(g.querySelectorAll('button'), (b) => b.textContent?.replace(/\s+/g, '')),
      ]);
    expect(names()).toEqual([
      ['白色戀人18枚入共20件', ['單一規格訂購20128']],
      ['HEATTECH圓領長袖共14件', ['黑M訂購1064', '黑L訂購4失敗13']],
    ]);
    // The five stops of one spec, as one picture a screen reader can say.
    expect(
      Array.from(list.querySelectorAll('ui-stations'), (s) => s.getAttribute('aria-label')),
    ).toEqual(['國內抵達 12、發送完成 8', '下單完成 6、海外抵達 4', '海外抵達 3']);

    const more = Array.from(list.querySelectorAll('button')).at(-1) as HTMLButtonElement;
    expect(more.textContent?.replace(/\s+/g, '')).toBe('另有2個規格還沒有人訂顯示');
    expect(more.getAttribute('aria-expanded')).toBe('false');
    more.click();
    fixture.detectChanges();
    expect(more.getAttribute('aria-expanded')).toBe('true');
    expect(more.textContent?.replace(/\s+/g, '')).toBe('另有2個規格還沒有人訂收起');
    expect(names().map(([product]) => product)).toEqual([
      '白色戀人18枚入共20件',
      'HEATTECH圓領長袖共14件',
      '抹茶巧克力共0件',
    ]);
    expect(list.querySelectorAll('ui-stations')).toHaveLength(5);
  });

  it('offers no such row when every spec has been ordered', async () => {
    const { el } = await setup();
    const list = el.querySelector('[data-testid="progress-cards"]') as HTMLElement;
    expect(list.textContent).not.toContain('還沒有人訂');
  });

  it('groups consecutive specs of a product', () => {
    expect(groupRows(ROWS).map((g) => [g.product, g.total, g.rows.map((r) => r.spec)])).toEqual([
      ['白色戀人 18 枚入', 20, ['單一規格']],
      ['HEATTECH 圓領長袖', 14, ['黑 M', '黑 L']],
    ]);
    // 未下單 and 失敗 are no stop on the way: they are kept beside the five.
    const [m, l] = groupRows(ROWS)[1].rows;
    expect(m.stations.map((c) => [c.name, c.count])).toEqual([
      ['下單完成', 6],
      ['海外抵達', 4],
      ['海外發送', 0],
      ['國內抵達', 0],
      ['發送完成', 0],
    ]);
    expect(m.stations.filter((c) => c.ready).map((c) => c.name)).toEqual(['國內抵達']);
    expect([l.unordered, l.failed]).toEqual([0, 1]);
  });
});

describe('a product a member proposed', () => {
  const rows = [...ROWS, row('p3', '限定玩偶', 'x', '預設', { [S.ORDERED]: 2 }, true)];
  rows[3].memberProposed = true;

  it.each([true, false])('is tagged 代購 and comes last (wide: %s)', async (wide) => {
    const { el } = await setup(rows, LifecycleStatus.CLOSED, [], '', wide);
    const box = el.querySelector(
      wide ? '[data-testid="progress-table"]' : '[data-testid="progress-cards"]',
    );
    const heads = [...(box?.querySelectorAll(wide ? 'th[scope="colgroup"]' : 'h3') ?? [])];
    expect(heads.map((h) => !!h.querySelector('ui-tag'))).toEqual([false, false, true]);
    expect(heads[2].querySelector('ui-tag')?.textContent?.trim()).toBe('代購');
  });
});

describe('ProgressPageComponent tracking numbers', () => {
  const block = (el: HTMLElement) =>
    el.querySelector('[data-testid="tracking-numbers"]') as HTMLElement;

  it('hands the overseas numbers of the group buy to the one block', async () => {
    const { el, manager } = await setup(
      ROWS,
      LifecycleStatus.CLOSED,
      [tn('t1', 'JP100', '空運'), tn('t2', 'JP200')],
      'g1',
    );
    expect(manager.getSpecSummary).toHaveBeenCalledWith('g1');
    expect(block(el).querySelector('h3')?.textContent?.trim()).toBe('海外寄出的追蹤號碼');
    expect(
      Array.from(block(el).querySelectorAll('[data-tracking]')).map((r) =>
        r.getAttribute('data-tracking'),
      ),
    ).toEqual(['t1', 't2']);
  });

  it('sits in the right column on a wide screen, once', async () => {
    const { el } = await setup(ROWS, LifecycleStatus.CLOSED, [tn('t1', 'JP100')], 'g1', true);
    expect(el.querySelectorAll('app-tracking-numbers')).toHaveLength(1);
    const aside = el.querySelector('aside') as HTMLElement;
    expect(aside.contains(block(el))).toBe(true);
    // Under the sheet that is already there.
    const sheet = aside.querySelector('ui-sheet') as HTMLElement;
    expect(
      sheet.compareDocumentPosition(block(el)) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it('is one folded row above the phone list on a narrow screen, once, outside the right column', async () => {
    const { el } = await setup(ROWS, LifecycleStatus.CLOSED, [], 'g1', false);
    expect(el.querySelectorAll('app-tracking-numbers')).toHaveLength(1);
    expect((el.querySelector('aside') as HTMLElement).contains(block(el))).toBe(false);
    const fold = el.querySelector('[data-testid="tracking-phone"]') as HTMLElement;
    expect(fold.contains(block(el))).toBe(true);
    expect(block(el).classList).toContain('bare');
    expect(block(el).querySelector('ui-sheet')).toBeNull();
    expect(fold.querySelector('ui-fold .name')?.textContent?.trim()).toBe('海外寄出的追蹤號碼');
    expect(fold.querySelector('ui-fold .now')?.textContent?.trim()).toBe('還沒有');
    expect(fold.getAttribute('aria-label')).toBe('海外寄出的追蹤號碼');
    const phone = el.querySelector('[data-testid="progress-cards"]') as HTMLElement;
    expect(fold.compareDocumentPosition(phone) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Nothing is left after the list.
    expect(phone.compareDocumentPosition(block(el)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeFalsy();
    expect(el.querySelector('.tracking')).toBeNull();
    // Closed on arrival.
    expect(fold.querySelector('details')?.open).toBe(false);
  });

  it('counts the numbers in the fold row and follows a change, staying as the user left it', async () => {
    const { el, fixture } = await setup(
      ROWS,
      LifecycleStatus.CLOSED,
      [tn('t1', 'JP100'), tn('t2', 'JP200')],
      'g1',
      false,
    );
    const now = () => el.querySelector('[data-testid="tracking-phone"] .now')?.textContent?.trim();
    expect(now()).toBe('2 個');
    (el.querySelector('[data-testid="tracking-phone"] summary') as HTMLElement).click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    (block(el).querySelector('button[data-act="add"]') as HTMLButtonElement).click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    const input = block(el).querySelector('[data-testid="tracking-number"]') as HTMLInputElement;
    input.value = 'JP999';
    input.dispatchEvent(new Event('input'));
    (block(el).querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
    expect(now()).toBe('1 個');
    expect(
      (el.querySelector('[data-testid="tracking-phone"] ui-fold') as HTMLElement).classList,
    ).toContain('is-open');
  });

  it('has no folded row on a wide screen', async () => {
    const { el } = await setup(ROWS, LifecycleStatus.CLOSED, [], 'g1', true);
    expect(el.querySelector('[data-testid="tracking-phone"]')).toBeNull();
    expect(block(el).classList).not.toContain('bare');
  });

  it('is the headed sheet with one quiet line when there are none, and takes the list a change answers with', async () => {
    const { el, manager, fixture } = await setup(ROWS, LifecycleStatus.CLOSED, [], 'g1');
    expect(block(el).querySelector('ui-sheet header h3')?.textContent).toContain(
      '海外寄出的追蹤號碼',
    );
    expect(block(el).querySelector('[data-testid="tracking-empty"]')?.textContent).toContain(
      '還沒有追蹤號碼。',
    );
    const add = block(el).querySelector('header button[data-act="add"]') as HTMLButtonElement;
    add.click();
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    const input = block(el).querySelector('[data-testid="tracking-number"]') as HTMLInputElement;
    input.value = 'JP999';
    input.dispatchEvent(new Event('input'));
    (
      Array.from(block(el).querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === '新增' && b.getAttribute('type') === 'submit',
      ) as HTMLButtonElement
    ).click();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
    expect(manager.addTrackingNumber).toHaveBeenCalledWith({
      target: { case: 'groupBuyId', value: 'g1' },
      number: 'JP999',
      note: '',
    });
    expect(block(el).querySelector('[data-tracking="t9"]')?.textContent).toContain('JP999');
  });

  it('can be used on an archived group buy', async () => {
    const { el } = await setup(ROWS, LifecycleStatus.ARCHIVED);
    expect((block(el).querySelector('button[data-act="add"]') as HTMLButtonElement).disabled).toBe(
      false,
    );
  });
});

describe('a bundle on 到貨進度', () => {
  const piece = (specId: string, spec: string, quantities: Partial<Record<S, number>>) => {
    const r = row('box', '公仔盒', specId, spec, quantities);
    r.bundle = true;
    return r;
  };
  const pieces = [piece('a', 'A 款', { [S.ORDERED]: 2 }), piece('b', 'B 款', { [S.UNORDERED]: 1 })];

  const listed = (el: HTMLElement) =>
    [el.querySelector('[data-testid="progress-table"] '), el.querySelector('.phone')]
      .map((part) => part?.textContent ?? '')
      .join(' ');

  it('leaves its pieces out of the table and the phone list, not out of the figures', async () => {
    const { el } = await setup([...ROWS, ...pieces]);
    for (const name of ['公仔盒', 'A 款', 'B 款']) expect(listed(el)).not.toContain(name);
    expect(el.querySelector('tbody th[scope="row"] button')).not.toBeNull();
    expect(el.querySelector('.phone button.spec')).not.toBeNull();
    const figure = (from: HTMLElement, i: number) =>
      from.querySelectorAll('.tally dd')[i]?.textContent?.trim();
    const footer = (from: HTMLElement) => from.querySelector('tfoot td')?.textContent?.trim() ?? '';
    const withBoxes = [figure(el, 1), figure(el, 2), footer(el)];
    TestBed.resetTestingModule();
    const plain = await setup(ROWS);
    expect(withBoxes).toEqual([
      `${Number.parseInt(figure(plain.el, 1) ?? '', 10) + 3}件`,
      `${Number.parseInt(figure(plain.el, 2) ?? '', 10) + 1}件`,
      `${Number(footer(plain.el)) + 3}`,
    ]);
  });

  it('offers no 整批推進 when only bundle pieces could move', async () => {
    const { el } = await setup(pieces);
    expect(el.querySelector('[data-testid="batch-link"]')).toBeNull();
    expect(el.textContent).not.toContain('目前沒有可以推進的商品');
  });

  it('says nothing can move only when no bundle can either', async () => {
    const done = row('p1', 'HEATTECH', 's', '黑 M', { [S.DELIVERED]: 1 });
    const waiting = await setup([done, ...pieces]);
    expect(waiting.el.textContent).not.toContain('目前沒有可以推進的商品');
    TestBed.resetTestingModule();
    const arrived = await setup([done, piece('a', 'A 款', { [S.ARRIVED_DOMESTIC]: 2 })]);
    expect(arrived.el.textContent).toContain('目前沒有可以推進的商品');
  });

  it('keeps the hints about pressing a number or a row only where something can be pressed', async () => {
    const mixed = await setup([...ROWS, ...pieces]);
    expect(mixed.el.textContent).toContain('點一列，推進這個規格的狀態。');
    expect(mixed.el.textContent).toContain('點一個數字，推進那個規格');
    TestBed.resetTestingModule();
    const boxes = await setup(pieces);
    expect(boxes.el.textContent).not.toContain('點一列');
    expect(boxes.el.textContent).not.toContain('點一個數字');
    expect(boxes.el.querySelector('[data-testid="progress-table"]')).toBeNull();
    expect(boxes.el.querySelector('[data-testid="progress-cards"]')).toBeNull();
    expect(boxes.el.textContent).not.toContain('還沒有商品');
    expect(boxes.el.querySelector('app-tracking-numbers')).not.toBeNull();
    expect(boxes.el.querySelector('[data-testid="bundle-section"]')).not.toBeNull();
    TestBed.resetTestingModule();
    const plain = await setup(ROWS);
    expect(plain.el.querySelector('[data-testid="bundle-section"]')).toBeNull();
  });
});
