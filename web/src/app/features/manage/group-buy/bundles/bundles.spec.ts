import { NEVER } from 'rxjs';
import { UiDialog, UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { create, toJson, type MessageInitShape } from '@bufbuild/protobuf';
import {
  BundleSchema,
  GroupBuySchema,
  OrderItemStatus as S,
  PreviewBundleChangeResponseSchema,
  ProductSchema,
  type Bundle,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { describe, expect, it, vi } from 'vitest';
import {
  BundleSeenSchema,
  ContactPlatform,
  ErrorDetailSchema,
  LifecycleStatus,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  advanceRequest,
  canFailBundle,
  changeOwnerRequest,
  changeOwnerText,
  hasUnsettled,
  moveRequest,
  moveText,
  orderLine,
  piecesAt,
  seenOf,
  shareStaysText,
  tally,
  type BundleData,
} from './bundle-view';
import { DIALOG_DATA } from '@angular/cdk/dialog';
import { signal, type Type } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Code, ConnectError } from '@connectrpc/connect';
import { AdvanceDialogComponent, type AdvanceDialogData } from './advance-dialog';
import { FailDialogComponent, type FailDialogData } from './fail-dialog';
import { MoveDialogComponent, type MoveDialogData } from './move-dialog';
import { OwnerDialogComponent, type OwnerDialogData } from './owner-dialog';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { BundleSectionComponent } from './bundle-section';

/** A box of three pieces, A 款 twice. */
const BOX = create(ProductSchema, {
  id: 'p1',
  name: '公仔盒',
  priceOriginal: '4000',
  bundle: { maxBundles: 4 },
  specs: [
    { id: 'a', name: 'A 款', bundleQuantity: 2 },
    { id: 'b', name: 'B 款', bundleQuantity: 1 },
    { id: 'c', name: 'C 款', bundleQuantity: 1 },
  ],
});

const MEI = { userId: 'u-mei', displayName: '小美', orderId: 'o-mei' };
const HUA = { userId: 'u-hua', displayName: '小華', orderId: 'o-hua' };

function shareOf(
  person: typeof MEI,
  orderItemId: string,
  quantity = 1,
  extra: { fallback?: boolean; status?: S; amount?: bigint } = {},
) {
  return {
    person,
    orderItemId,
    quantity,
    fallback: extra.fallback ?? false,
    status: extra.status ?? S.UNORDERED,
    unitPrice: 220n,
    amount: extra.amount ?? 220n * BigInt(quantity),
  };
}

/** Bundle 1, 小美's: she claimed an A, 小華 claimed a B; an A and a C are unclaimed. */
function openOne(extra: MessageInitShape<typeof BundleSchema> = {}): Bundle {
  return create(BundleSchema, {
    id: 'bd1',
    productId: 'p1',
    number: 1,
    owner: MEI,
    unclaimed: 2,
    fallAmount: 660n,
    claimedAmount: 220n,
    ownerTotal: 880n,
    pieces: [
      { specId: 'a', total: 2, unclaimed: 1, shares: [shareOf(MEI, 'i1')] },
      { specId: 'b', total: 1, shares: [shareOf(HUA, 'i2')] },
      { specId: 'c', total: 1, unclaimed: 1 },
    ],
    ...(extra as object),
  });
}

/** The same bundle settled: what was unclaimed is 小美's. */
function settledOne(extra: MessageInitShape<typeof BundleSchema> = {}): Bundle {
  return openOne({
    unclaimed: 0,
    settledAt: { seconds: 1n },
    pieces: [
      {
        specId: 'a',
        total: 2,
        shares: [shareOf(MEI, 'i1'), shareOf(MEI, 'f1', 1, { fallback: true })],
      },
      { specId: 'b', total: 1, shares: [shareOf(HUA, 'i2')] },
      {
        specId: 'c',
        total: 1,
        shares: [shareOf(MEI, 'f2', 1, { fallback: true, amount: 440n })],
      },
    ],
    ...(extra as object),
  });
}

const seenJson = (b: ReturnType<typeof openOne>) => toJson(BundleSeenSchema, seenOf(b));

describe('seenOf (what a manager saw of one bundle)', () => {
  it('names the unclaimed of an unsettled bundle', () => {
    expect(seenJson(openOne())).toEqual({
      bundleId: 'bd1',
      ownerUserId: 'u-mei',
      fallen: [
        { specId: 'a', quantity: 1 },
        { specId: 'c', quantity: 1 },
      ],
      fallAmount: '660',
    });
  });

  it('names the fallen lines of a settled one', () => {
    expect(seenJson(settledOne())).toMatchObject({
      settled: true,
      fallen: [
        { specId: 'a', quantity: 1 },
        { specId: 'c', quantity: 1 },
      ],
    });
  });

  it('counts claims, leaving out what fell', () => {
    expect(tally(settledOne())).toEqual({ claimed: 2, total: 4 });
  });
});

describe('advanceRequest', () => {
  it('leaving unordered sends what was seen of each bundle and no pieces', () => {
    const req = advanceRequest('g1', S.UNORDERED, S.ORDERED, [
      { bundle: openOne(), skip: new Set(['b']) },
    ]);
    expect(req.bundles).toEqual([{ bundleId: 'bd1', specIds: [], seen: seenOf(openOne()) }]);
  });

  it('later names the ticked pieces, or none for all of them', () => {
    const at = (status: S) =>
      settledOne({
        pieces: [
          { specId: 'a', total: 2, shares: [shareOf(HUA, 'x', 2, { status })] },
          { specId: 'b', total: 1, shares: [shareOf(HUA, 'y', 1, { status })] },
        ],
      });
    const all = advanceRequest('g1', S.ORDERED, S.ARRIVED_OVERSEAS, [
      { bundle: at(S.ORDERED), skip: new Set() },
    ]);
    expect(all.bundles).toEqual([{ bundleId: 'bd1', specIds: [], seen: undefined }]);
    const some = advanceRequest('g1', S.ORDERED, S.ARRIVED_OVERSEAS, [
      { bundle: at(S.ORDERED), skip: new Set(['b']) },
    ]);
    expect(some.bundles).toEqual([{ bundleId: 'bd1', specIds: ['a'], seen: undefined }]);
  });

  it('counts an unclaimed piece of an unsettled bundle as unordered, and nothing of a failed one', () => {
    expect(piecesAt(openOne(), S.UNORDERED).map((p) => [p.specId, p.quantity])).toEqual([
      ['a', 2],
      ['b', 1],
      ['c', 1],
    ]);
    expect(piecesAt(openOne({ failedAt: { seconds: 1n } }), S.UNORDERED)).toEqual([]);
  });

  it('says what falls in the line of the confirmation', () => {
    expect(orderLine(openOne(), BOX)).toBe(
      '第 1 套：還有 2 個沒有人認領（A 款、C 款），會歸主人「小美」，NT$660。',
    );
    expect(orderLine(openOne({ pieces: [{ specId: 'b', total: 1, shares: [] }] }), BOX)).toBe(
      '第 1 套：1 個都有人認領。',
    );
  });
});

describe('the requests of a previewed change', () => {
  const preview = create(PreviewBundleChangeResponseSchema, {
    seen: { bundleId: 'bd1', ownerUserId: 'u-mei', ownerName: '小美', settled: true },
    receiverAmount: 600n,
    giverAmount: 660n,
    giverUserId: 'u-hua',
    lineQuantity: 2,
    worstCaseAmount: 2640n,
  });
  const contact = { platform: ContactPlatform.LINE, handle: ' @a ', note: '' };

  it('send what the preview gave, and a contact only for somebody without an order', () => {
    const change = changeOwnerRequest('u-new', preview, contact, false);
    expect(change.seen).toBe(preview.seen);
    expect(change).toMatchObject({ expectedReceiverAmount: 600n, expectedConfirmedShare: false });
    expect(change.contact).toMatchObject({ handle: '@a' });
    const move = moveRequest(
      'i2',
      1,
      'u-mei',
      { ...preview, receiverHasOrder: true },
      contact,
      true,
    );
    expect(move).toEqual({
      orderItemId: 'i2',
      quantity: 1,
      toUserId: 'u-mei',
      contact: undefined,
      expectedFromUserId: 'u-hua',
      expectedOwnerUserId: 'u-mei',
      expectedLineQuantity: 2,
      expectedReceiverAmount: 600n,
      expectedGiverAmount: 660n,
      expectedConfirmedShare: true,
    });
  });

  it('words the change of owner from the preview', () => {
    const before = create(PreviewBundleChangeResponseSchema, {
      seen: { ownerName: '小美' },
      worstCaseAmount: 2640n,
    });
    expect(changeOwnerText(openOne(), '阿哲', before)).toBe(
      '把第 1 套的主人從「小美」換成「阿哲」？之後沒有人認領的會歸「阿哲」，照他現在的價格最多 NT$2,640。「阿哲」會收到一封信，他的名稱會顯示給登入的人看。',
    );
    const after = create(PreviewBundleChangeResponseSchema, {
      seen: {
        ownerName: '小美',
        settled: true,
        fallen: [
          { specId: 'a', quantity: 1 },
          { specId: 'c', quantity: 2 },
        ],
      },
      giverAmount: 660n,
      receiverAmount: 600n,
    });
    expect(changeOwnerText(settledOne(), '阿哲', after)).toBe(
      '把第 1 套的主人從「小美」換成「阿哲」？歸「小美」的 3 個會移到「阿哲」的訂單：「小美」的商品金額少 NT$660，「阿哲」的多 NT$600。「小美」自己認領的 1 個留著。「阿哲」會收到一封信，他的名稱會顯示給登入的人看。',
    );
  });

  it('names the prices of a move where the line has them', () => {
    const o = { from: '小華', to: '小美', piece: 'A 款', quantity: 1 };
    const amounts = { giverAmount: 220n, receiverAmount: 200n };
    expect(moveText({ ...o, ...amounts, priced: true, fallen: false })).toBe(
      '把「小華」的 A 款 1 個移給「小美」？「小華」的商品金額少 NT$220（「小華」認領時的價格），「小美」的多 NT$200（「小美」現在的價格）。「小美」的名稱會顯示給登入的人看。',
    );
    expect(moveText({ ...o, ...amounts, priced: true, fallen: true })).toContain(
      '少 NT$220（歸給「小華」時的價格）',
    );
    expect(moveText({ ...o, ...amounts, priced: false, fallen: false })).toContain(
      '整單結算，金額結算時才算。',
    );
  });
});

describe('the sentences about a confirmed cost share', () => {
  const settled = settledOne();
  const open = openOne({ id: 'bd2' });

  it('asks to wait while a bundle other than the excluded one is unsettled', () => {
    expect(hasUnsettled([settled, open])).toBe(true);
    expect(hasUnsettled([settled, open], 'bd2')).toBe(false);
    expect(hasUnsettled([openOne({ failedAt: { seconds: 1n } })])).toBe(false);
    expect(shareStaysText('小美', true)).toBe(
      '已經確定的分攤不會跟著移，仍然算在「小美」的帳上。要重新算，請等每一套都結算之後，再到費用頁取消分攤、重新確定。現在先不要取消：取消之後，要到那時才能再確定。',
    );
    expect(shareStaysText('小美', false)).toBe(
      '已經確定的分攤不會跟著移，仍然算在「小美」的帳上。要重新算，請在這之後到費用頁取消分攤，再確定一次。',
    );
  });

  it('offers 標成失敗 until something was handed over', () => {
    expect(canFailBundle(settled)).toBe(true);
    expect(
      canFailBundle(
        settledOne({
          pieces: [
            { specId: 'a', total: 1, shares: [shareOf(HUA, 'x', 1, { status: S.DELIVERED })] },
          ],
        }),
      ),
    ).toBe(false);
  });
});

const WAIT = '要重新算，請等每一套都結算之後，再到費用頁取消分攤、重新確定。';
const NOW = '要重新算，請在這之後到費用頁取消分攤，再確定一次。';

const conflict = (ownerName?: string) =>
  new ConnectError('changed', Code.FailedPrecondition, undefined, [
    {
      desc: ErrorDetailSchema,
      value: { reason: 'CONFLICT', bundles: ownerName ? [{ bundleId: 'bd1', ownerName }] : [] },
    },
  ]);

/** A read that gives each of `states` in turn, then the last one again. */
function reads(...states: Bundle[][]) {
  let n = 0;
  return vi.fn(async (): Promise<BundleData> => {
    const bundles = states[Math.min(n++, states.length - 1)];
    return { open: true, products: [BOX], bundles };
  });
}

const preview = (of: Partial<Record<string, unknown>> = {}) =>
  create(PreviewBundleChangeResponseSchema, {
    seen: { bundleId: 'bd1', ownerUserId: 'u-mei', ownerName: '小美' },
    receiverHasOrder: true,
    worstCaseAmount: 2640n,
    ...of,
  });

const lookupUser = vi.fn(async (id: string) =>
  create(UserRefSchema, { id, displayName: id === 'u-zhe' ? '阿哲' : '小美' }),
);

async function render<C>(component: Type<C>, data: object) {
  const ref = {
    submitting: signal(false),
    dirty: signal(false),
    close: vi.fn(),
    requestClose: vi.fn(),
    titleId: 't',
    sheet: false,
    full: false,
  };
  TestBed.configureTestingModule({
    providers: [
      { provide: DIALOG_DATA, useValue: data },
      { provide: UiDialogRef, useValue: ref },
    ],
  });
  const fixture = TestBed.createComponent(component);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const button = (text: string) =>
    [...el.querySelectorAll('button')].find((b) => b.textContent?.trim() === text);
  const click = async (text: string) => {
    must(button(text)).click();
    await settle();
  };
  const text = (id: string) => el.querySelector(`[data-testid="${id}"]`)?.textContent?.trim() ?? '';
  const find = async (userId: string) => {
    const input = must(el.querySelector<HTMLInputElement>('[data-testid="user-id"]'));
    input.value = userId;
    await click('查詢');
  };
  /** Types in the ID field without pressing 查詢. */
  const type = async (userId: string) => {
    const input = must(el.querySelector<HTMLInputElement>('[data-testid="user-id"]'));
    input.value = userId;
    input.dispatchEvent(new Event('input'));
    await settle();
  };
  return { el, ref, settle, button, click, text, find, type };
}

const ownerData = (of: Partial<OwnerDialogData> = {}): OwnerDialogData => ({
  mode: 'change',
  productId: 'p1',
  bundleId: 'bd1',
  number: 1,
  read: reads([openOne()]),
  lookupUser,
  preview: vi.fn(async () => preview()),
  open: vi.fn(async () => ({})),
  change: vi.fn(async () => ({})),
  ...of,
});

const moveData = (of: Partial<MoveDialogData> = {}): MoveDialogData => ({
  bundleId: 'bd1',
  number: 1,
  orderItemId: 'i2',
  read: reads([settledOne()]),
  lookupUser,
  preview: vi.fn(async () =>
    preview({ giverAmount: 220n, receiverAmount: 200n, giverUserId: 'u-hua', lineQuantity: 1 }),
  ),
  move: vi.fn(async () => ({})),
  ...of,
});

/** The element a test relies on; fails the test where there is none. */
function must<T>(found: T | null | undefined): T {
  if (found === null || found === undefined) throw new Error('not found');
  return found;
}

const failData = (of: Partial<FailDialogData> & { bundles?: Bundle[] } = {}): FailDialogData => ({
  bundleId: 'bd1',
  number: 1,
  read: vi.fn(async () => ({
    open: true,
    products: [BOX],
    bundles: of.bundles ?? [settledOne()],
    confirmedShare: true,
  })),
  fail: vi.fn(async () => ({})),
  ...of,
});

const calls = (fn: unknown) => (fn as ReturnType<typeof vi.fn>).mock.calls.map((c) => c[0]);

describe('the move dialog', () => {
  it("states both amounts when the two people's unit prices differ, and sends them", async () => {
    const data = moveData();
    const t = await render(MoveDialogComponent, data);
    expect(t.text('change-text')).toBe(
      '把「小華」的 B 款 1 個移給「小美」？「小華」的商品金額少 NT$220（「小華」認領時的價格），「小美」的多 NT$200（「小美」現在的價格）。「小美」的名稱會顯示給登入的人看。',
    );
    expect(calls(data.preview)).toEqual([
      { change: { case: 'moveOrderItemId', value: 'i2' }, quantity: 1, userId: 'u-mei' },
    ]);
    await t.click('移過去');
    expect(calls(data.move)[0]).toMatchObject({
      orderItemId: 'i2',
      toUserId: 'u-mei',
      expectedFromUserId: 'u-hua',
      expectedOwnerUserId: 'u-mei',
      expectedLineQuantity: 1,
      expectedReceiverAmount: 200n,
      expectedGiverAmount: 220n,
      expectedConfirmedShare: false,
    });
    expect(t.ref.close).toHaveBeenCalledWith(true);
  });

  it('keeps the typed user ID in its field while and after 查詢 re-reads', async () => {
    const data: BundleData = { open: true, products: [BOX], bundles: [settledOne()] };
    let answer: () => void = () => undefined;
    const read = vi
      .fn<() => Promise<BundleData>>()
      .mockResolvedValueOnce(data)
      .mockImplementation(() => new Promise((done) => (answer = () => done(data))));
    const t = await render(MoveDialogComponent, moveData({ read }));
    const field = () => t.el.querySelector<HTMLInputElement>('[data-testid="user-id"]')?.value;
    await t.find('u-zhe');
    expect(read).toHaveBeenCalledTimes(2);
    expect(t.text('change-text')).toBe('');
    expect(field()).toBe('u-zhe');
    answer();
    await t.settle();
    expect(t.text('change-text')).toContain('移給「阿哲」');
    expect(field()).toBe('u-zhe');
  });

  it('handles NotFound as a change: says so, reads again and sends nothing more', async () => {
    const move = vi.fn(async () => {
      throw new ConnectError('gone', Code.NotFound);
    });
    const data = moveData({ move, read: reads([settledOne()], [openOne()]) });
    const t = await render(MoveDialogComponent, data);
    await t.click('移過去');
    expect(move).toHaveBeenCalledTimes(1);
    expect(t.text('flow-notice')).toContain('剛剛有變動，請再確認一次');
    expect(t.el.textContent).toContain('這一筆已經不能移了');
    expect(t.button('移過去')?.disabled).toBe(true);
  });

  it('after a lost answer on a line that changed offers only closing', async () => {
    const two = (quantity: number) =>
      settledOne({
        pieces: [{ specId: 'b', total: 2, shares: [shareOf(HUA, 'i2', quantity)] }],
      });
    const move = vi.fn(async () => {
      throw new ConnectError('', Code.DeadlineExceeded);
    });
    const t = await render(
      MoveDialogComponent,
      moveData({ move, read: reads([two(2)], [two(1)]) }),
    );
    await t.click('移過去');
    expect(move).toHaveBeenCalledTimes(1);
    expect(t.el.textContent).toContain('可能已經移過');
    expect(t.button('移過去')).toBeUndefined();
  });

  it('after a lost answer on an unchanged line waits for another press', async () => {
    const move = vi.fn(async () => {
      throw new ConnectError('', Code.Unavailable);
    });
    const t = await render(MoveDialogComponent, moveData({ move }));
    await t.click('移過去');
    expect(move).toHaveBeenCalledTimes(1);
    expect(t.text('flow-notice')).toContain('沒有收到回應');
    expect(t.button('移過去')?.disabled).toBe(false);
  });
});

describe('the owner dialog after a CONFLICT', () => {
  const stale = preview({ worstCaseAmount: 2640n });
  const fresh = preview({
    seen: { bundleId: 'bd1', ownerUserId: 'u-new', ownerName: '阿明' },
    worstCaseAmount: 3000n,
    receiverHasOrder: true,
  });
  const byNewOwner = openOne({ owner: { userId: 'u-new', displayName: '阿明' } });

  it('redraws from a new read, names the owner the server says, and needs a new press', async () => {
    const change = vi.fn().mockRejectedValueOnce(conflict('阿明')).mockResolvedValue({});
    const data = ownerData({
      change,
      read: reads([openOne()], [byNewOwner]),
      preview: vi.fn().mockResolvedValueOnce(stale).mockResolvedValue(fresh),
    });
    const t = await render(OwnerDialogComponent, data);
    await t.find('u-zhe');
    expect(t.text('change-text')).toContain('從「小美」換成「阿哲」');
    expect(t.el.textContent).not.toContain('阿明');
    await t.click('換主人');
    expect(change).toHaveBeenCalledTimes(1);
    expect(t.text('flow-notice')).toContain('剛剛有變動，請再確認一次');
    expect(t.text('flow-notice')).toContain('第 1 套的主人現在是「阿明」');
    expect(t.text('change-text')).toContain('從「阿明」換成「阿哲」');
    expect(t.text('change-text')).toContain('NT$3,000');
    expect(t.ref.close).not.toHaveBeenCalled();
    await t.click('換主人');
    expect(calls(change)[1].seen).toBe(fresh.seen);
  });

  it('redraws the same way when the detail names no bundle', async () => {
    const change = vi.fn().mockRejectedValueOnce(conflict()).mockResolvedValue({});
    const data = ownerData({
      change,
      read: reads([openOne()], [byNewOwner]),
      preview: vi.fn().mockResolvedValueOnce(stale).mockResolvedValue(fresh),
    });
    const t = await render(OwnerDialogComponent, data);
    await t.find('u-zhe');
    await t.click('換主人');
    expect(change).toHaveBeenCalledTimes(1);
    expect(t.text('flow-notice')).toBe('剛剛有變動，請再確認一次');
    expect(t.text('change-text')).toContain('從「阿明」換成「阿哲」');
  });

  it('keeps the confirm off when the new read fails', async () => {
    const change = vi.fn().mockRejectedValue(conflict('阿明'));
    const read = vi
      .fn()
      .mockResolvedValueOnce({ open: true, products: [BOX], bundles: [openOne()] })
      .mockRejectedValue(new ConnectError('', Code.Unavailable));
    const t = await render(OwnerDialogComponent, ownerData({ change, read }));
    await t.find('u-zhe');
    await t.click('換主人');
    expect(t.text('flow-notice')).toContain('第 1 套的主人現在是「阿明」');
    expect(t.el.querySelector('ui-load-error')).not.toBeNull();
    expect(t.button('換主人')?.disabled).toBe(true);
  });
});

describe('a user ID edited after its lookup', () => {
  it('keeps 查詢 level with the field when an error shows under it', async () => {
    const t = await render(OwnerDialogComponent, ownerData());
    const row = must(t.el.querySelector<HTMLElement>('.find'));
    // From the top, so a line under the input does not move the button.
    expect(getComputedStyle(row).alignItems).toBe('flex-start');
    expect(getComputedStyle(must(t.button('查詢'))).marginTop).toBe('27.6px');
    expect(getComputedStyle(row).getPropertyValue('--ui-field-name-wrap').trim()).toBe('nowrap');
    expect(getComputedStyle(must(row.querySelector('ui-field'))).minWidth).toBe('0px');
  });

  it.each([
    ['換主人', ownerData(), '換主人', 'change'],
    ['開新的一套', ownerData({ mode: 'appoint', bundleId: '' }), '請「阿哲」當主人', 'open'],
    ['移給別人', moveData(), '移過去', 'move'],
  ] as const)('%s waits for 查詢 again', async (name, data, confirm, write) => {
    const component: Type<unknown> =
      name === '移給別人' ? MoveDialogComponent : OwnerDialogComponent;
    const send = (data as unknown as Record<string, ReturnType<typeof vi.fn>>)[write];
    const t = await render(component, data);
    await t.find('u-zhe');
    const button = must(t.button(confirm));
    expect(button.disabled).toBe(false);
    await t.type('u-other');
    expect(button.disabled).toBe(true);
    expect(t.text('change-text')).toBe('');
    button.click();
    await t.settle();
    expect(send).not.toHaveBeenCalled();
  });

  it.each([
    ['移給別人, where empty means the owner', MoveDialogComponent, moveData(), ''],
    ['換主人, which needs an ID', OwnerDialogComponent, ownerData(), '請貼上使用者 ID'],
  ] as const)('查詢 on an empty field: %s', async (_, component, data, words) => {
    const t = await render(component as Type<unknown>, data);
    await t.find('');
    expect(t.el.querySelector('.ui-field__error')?.textContent ?? '').toBe(words);
  });

  it('移給別人 previews the owner again once the field is emptied', async () => {
    const data = moveData();
    const t = await render(MoveDialogComponent, data);
    await t.find('u-zhe');
    await t.type('');
    expect(t.text('change-text')).toContain('移給「小美」');
    await t.click('移過去');
    expect(calls(data.move)[0]).toMatchObject({ toUserId: 'u-mei' });
  });

  it('drops the answer for an ID the field no longer holds', async () => {
    let answer: () => void = () => undefined;
    const slow = vi.fn(
      (id: string) =>
        new Promise<ReturnType<typeof create<typeof UserRefSchema>>>((done) => {
          answer = () => done(create(UserRefSchema, { id, displayName: '阿哲' }));
        }),
    );
    const data = ownerData({ lookupUser: slow });
    const t = await render(OwnerDialogComponent, data);
    await t.find('u-zhe');
    await t.type('u-other');
    answer();
    await t.settle();
    expect(data.preview).not.toHaveBeenCalled();
    expect(t.button('換主人')?.disabled).toBe(true);
  });

  it('drops the refusal of an ID the field no longer holds', async () => {
    let refuse: () => void = () => undefined;
    const slow = vi.fn(
      () =>
        new Promise<undefined>((_, fail) => {
          refuse = () => fail(new ConnectError('', Code.NotFound));
        }),
    );
    const t = await render(OwnerDialogComponent, ownerData({ lookupUser: slow }));
    await t.find('u-zhe');
    await t.type('u-other');
    refuse();
    await t.settle();
    expect(t.el.textContent).not.toContain('找不到這位使用者');
    // The same refusal for the ID still in the field is shown.
    await t.find('u-other');
    refuse();
    await t.settle();
    expect(t.el.textContent).toContain('找不到這位使用者');
  });

  it('換主人 stays off for who already owns the bundle, with nothing to preview', async () => {
    const t = await render(OwnerDialogComponent, ownerData());
    await t.find('u-mei');
    expect(t.el.textContent).toContain('「小美」已經是第 1 套的主人');
    expect(t.button('換主人')?.disabled).toBe(true);
  });
});

describe('the claimers offered by 換主人', () => {
  const ZHE = { userId: 'u-zhe', displayName: '阿哲', orderId: 'o-zhe' };
  /** 小美's bundle: 小華 claimed two, 阿哲 has only a piece that fell to him. */
  const claimed = () =>
    openOne({
      pieces: [
        { specId: 'a', total: 2, shares: [shareOf(MEI, 'i1'), shareOf(HUA, 'i2')] },
        { specId: 'b', total: 1, shares: [shareOf(HUA, 'i3')] },
        { specId: 'c', total: 1, shares: [shareOf(ZHE, 'f1', 1, { fallback: true })] },
      ],
    });
  const offered = (of: Partial<OwnerDialogData> = {}) =>
    ownerData({ bundle: claimed(), read: reads([claimed()]), ...of });
  const rows = (el: HTMLElement) =>
    [...el.querySelectorAll('[role="radiogroup"] ui-choice')].map((r) => r.textContent?.trim());
  const radio = (el: HTMLElement) =>
    must(el.querySelector<HTMLInputElement>('input[name="claimer"]'));
  const otherUser = (el: HTMLElement) =>
    must(el.querySelector<HTMLElement>('[data-testid="other-user"]'));

  it('lists them with their counts, without the owner and without fallen shares', async () => {
    const t = await render(OwnerDialogComponent, offered());
    expect(rows(t.el)).toEqual(['小華　2 個']);
    expect(t.el.textContent).toContain('這一套的認領人');
    expect(otherUser(t.el).hidden).toBe(true);
  });

  it('previews the picked one as a lookup of that ID does, and reaches the confirmation', async () => {
    const lookupUser = vi.fn(async (id: string) =>
      create(UserRefSchema, { id, displayName: '小華' }),
    );
    const typed = offered({ lookupUser });
    const a = await render(OwnerDialogComponent, typed);
    await a.find('u-hua');
    const looked = a.text('change-text');
    TestBed.resetTestingModule();
    const picked = offered();
    const b = await render(OwnerDialogComponent, picked);
    radio(b.el).click();
    await b.settle();
    expect(calls(picked.preview)).toEqual(calls(typed.preview));
    expect(b.text('change-text')).toBe(looked);
    expect(looked).toContain('換成「小華」');
    await b.click('換主人');
    expect(calls(picked.change)[0]).toMatchObject({ userId: 'u-hua' });
  });

  it('unticks the pick when an ID is typed, and waits for 查詢', async () => {
    const t = await render(OwnerDialogComponent, offered());
    radio(t.el).click();
    await t.settle();
    await t.click('其他人');
    await t.type('u-other');
    expect(radio(t.el).checked).toBe(false);
    expect(t.button('換主人')?.disabled).toBe(true);
    radio(t.el).click();
    await t.settle();
    expect(t.el.querySelector<HTMLInputElement>('[data-testid="user-id"]')?.value).toBe('');
    expect(t.button('換主人')?.disabled).toBe(false);
  });

  it('reveals the ID field with 其他人 and focuses it', async () => {
    const t = await render(OwnerDialogComponent, offered());
    document.body.appendChild(t.el);
    const button = must(t.button('其他人'));
    expect(button.getAttribute('aria-expanded')).toBe('false');
    await t.click('其他人');
    expect(button.getAttribute('aria-expanded')).toBe('true');
    expect(otherUser(t.el).hidden).toBe(false);
    expect(otherUser(t.el).textContent).toContain('新主人不一定要認領過。');
    expect(document.activeElement).toBe(t.el.querySelector('[data-testid="user-id"]'));
    t.el.remove();
  });

  it('names the list by its visible label, and 其他人 by what it reveals', async () => {
    const t = await render(OwnerDialogComponent, offered());
    const group = must(t.el.querySelector('[role="radiogroup"]'));
    const label = group.getAttribute('aria-labelledby');
    expect(t.el.querySelector(`#${label}`)?.textContent).toBe('這一套的認領人');
    expect(must(t.button('其他人')).getAttribute('aria-controls')).toBe(otherUser(t.el).id);
    expect(otherUser(t.el).id).not.toBe('');
  });

  it('confirms a claimer picked after 其他人 was typed in and closed', async () => {
    const t = await render(OwnerDialogComponent, offered());
    const field = () => must(t.el.querySelector<HTMLInputElement>('[data-testid="user-id"]'));
    await t.click('其他人');
    await t.type('u-other');
    await t.click('其他人');
    expect(field().value).toBe('');
    radio(t.el).click();
    await t.settle();
    expect(t.text('change-text')).toContain('換成「小華」');
    expect(t.button('換主人')?.disabled).toBe(false);
  });

  it('drops a looked-up user and the field error when 其他人 closes', async () => {
    const t = await render(OwnerDialogComponent, offered());
    await t.click('其他人');
    await t.find('u-zhe');
    expect(t.text('change-text')).not.toBe('');
    await t.click('其他人');
    expect(t.text('change-text')).toBe('');
    expect(t.button('換主人')?.disabled).toBe(true);
    await t.click('其他人');
    await t.find('');
    expect(t.el.textContent).toContain('請貼上使用者 ID');
    await t.click('其他人');
    expect(t.el.textContent).not.toContain('請貼上使用者 ID');
  });

  it('keeps a picked claimer when 其他人 is opened and closed untouched', async () => {
    const t = await render(OwnerDialogComponent, offered());
    radio(t.el).click();
    await t.settle();
    await t.click('其他人');
    await t.click('其他人');
    expect(radio(t.el).checked).toBe(true);
    expect(t.button('換主人')?.disabled).toBe(false);
  });

  it('leaves an unticked claimer unticked when 其他人 closes', async () => {
    const t = await render(OwnerDialogComponent, offered());
    radio(t.el).click();
    await t.settle();
    await t.click('其他人');
    await t.type('u-other');
    expect(radio(t.el).checked).toBe(false);
    await t.click('其他人');
    expect(radio(t.el).checked).toBe(false);
    expect(t.button('換主人')?.disabled).toBe(true);
  });

  it('locks the choices while the change is sent, and redraws the same user after a CONFLICT', async () => {
    let refuse: () => void = () => undefined;
    const change = vi.fn(() => new Promise((_, fail) => (refuse = () => fail(conflict('阿明')))));
    const t = await render(OwnerDialogComponent, offered({ change }));
    await t.click('其他人');
    await t.find('u-zhe');
    await t.click('換主人');
    const field = must(t.el.querySelector<HTMLInputElement>('[data-testid="user-id"]'));
    expect(must(t.button('其他人')).disabled).toBe(true);
    expect(radio(t.el).disabled).toBe(true);
    expect(field.disabled).toBe(true);
    expect(must(t.button('查詢')).disabled).toBe(true);
    refuse();
    await t.settle();
    expect(t.text('flow-notice')).toContain('剛剛有變動，請再確認一次');
    expect(t.text('change-text')).toContain('換成「阿哲」');
    expect(t.el.querySelector('ui-load-error')).toBeNull();
    expect(must(t.button('其他人')).disabled).toBe(false);
    expect(radio(t.el).disabled).toBe(false);
    expect(field.disabled).toBe(false);
  });

  it('shows the ID field directly, with no list, when nobody else claimed', async () => {
    const alone = openOne({ pieces: [{ specId: 'a', total: 2, shares: [shareOf(MEI, 'i1')] }] });
    const t = await render(OwnerDialogComponent, ownerData({ bundle: alone }));
    expect(t.el.querySelector('[role="radiogroup"]')).toBeNull();
    expect(t.button('其他人')).toBeUndefined();
    expect(otherUser(t.el).hidden).toBe(false);
    expect(t.el.textContent).not.toContain('新主人不一定要認領過。');
  });
});

describe('opening a bundle', () => {
  it('asks for a contact, and retries a lost answer with the same ID', async () => {
    const open = vi.fn().mockRejectedValueOnce(new ConnectError('', Code.DeadlineExceeded));
    const data = ownerData({
      mode: 'appoint',
      bundleId: '',
      number: 3,
      open,
      preview: vi.fn(async () => preview({ seen: undefined, receiverHasOrder: false })),
    });
    const t = await render(OwnerDialogComponent, data);
    await t.find('u-zhe');
    expect(t.text('change-text')).toBe(
      '請「阿哲」當第 3 套的主人。沒有人認領的會歸他，照他現在的價格最多 NT$2,640。他會收到一封信，他的名稱會顯示給登入的人看。',
    );
    await t.click('請「阿哲」當主人');
    expect(open).not.toHaveBeenCalled();
    const select = must(t.el.querySelector<HTMLSelectElement>('select'));
    select.selectedIndex = 1;
    select.dispatchEvent(new Event('change'));
    const handle = must(t.el.querySelector<HTMLInputElement>('[data-field="handle"]'));
    handle.value = 'zhe';
    handle.dispatchEvent(new Event('input'));
    await t.click('請「阿哲」當主人');
    await t.click('請「阿哲」當主人');
    expect(open).toHaveBeenCalledTimes(2);
    expect(calls(open)[0].id).toBe(calls(open)[1].id);
    expect(calls(open)[0].contact).toMatchObject({ handle: 'zhe' });
  });
});

describe('the sentence about a confirmed share', () => {
  const unsettled = openOne({ id: 'bd2', number: 2 });
  const shared = () =>
    preview({ hasConfirmedShare: true, giverAmount: 220n, receiverAmount: 200n });

  it('asks to wait while a bundle is unsettled, in all three dialogs', async () => {
    const owner = await render(
      OwnerDialogComponent,
      ownerData({
        read: reads([settledOne(), unsettled]),
        preview: vi.fn(async () => shared()),
      }),
    );
    await owner.find('u-zhe');
    expect(owner.text('share-warning')).toContain(WAIT);
    TestBed.resetTestingModule();
    const move = await render(
      MoveDialogComponent,
      moveData({
        read: reads([settledOne(), unsettled]),
        preview: vi.fn(async () => shared()),
      }),
    );
    expect(move.text('share-warning')).toContain(WAIT);
    TestBed.resetTestingModule();
    const fail = await render(
      FailDialogComponent,
      failData({ bundles: [settledOne(), unsettled] }),
    );
    expect(fail.text('share-warning')).toContain(WAIT);
  });

  it('says to re-confirm afterwards once every bundle is settled, the failing one aside', async () => {
    const t = await render(FailDialogComponent, failData({ bundles: [openOne()] }));
    expect(t.text('share-warning')).toContain(NOW);
  });

  it('sends expected_confirmed_share exactly when the sentence was shown', async () => {
    const warned = ownerData({ preview: vi.fn(async () => shared()) });
    const a = await render(OwnerDialogComponent, warned);
    await a.find('u-zhe');
    expect(a.text('share-warning')).not.toBe('');
    await a.click('換主人');
    expect(calls(warned.change)[0].expectedConfirmedShare).toBe(true);
    TestBed.resetTestingModule();
    const quiet = ownerData();
    const b = await render(OwnerDialogComponent, quiet);
    await b.find('u-zhe');
    expect(b.text('share-warning')).toBe('');
    await b.click('換主人');
    expect(calls(quiet.change)[0].expectedConfirmedShare).toBe(false);
  });
});

describe('the fail dialog', () => {
  it('reads the bundle when it opens and shows its status and owner', async () => {
    const data = failData({ bundles: [settledOne()] });
    const t = await render(FailDialogComponent, data);
    expect(data.read).toHaveBeenCalledTimes(1);
    expect(t.text('fail-now')).toBe('現在：已結算・主人「小美」');
    expect(t.text('change-text')).toBe(
      '把第 1 套標成失敗？裡面每個子項目都會一起失敗，包含已經認領的 2 個人，都不收商品的錢。不能復原，也不能只讓其中一個失敗。',
    );
    await t.click('整套標成失敗');
    expect(calls(data.fail)).toEqual([{ bundleId: 'bd1', expectedConfirmedShare: true }]);
  });

  it('claims no confirmed share was shown when there is none', async () => {
    const data = failData({
      read: vi.fn(async () => ({
        open: true,
        products: [BOX],
        bundles: [settledOne()],
        confirmedShare: false,
      })),
    });
    const t = await render(FailDialogComponent, data);
    await t.click('整套標成失敗');
    expect(calls(data.fail)).toEqual([{ bundleId: 'bd1', expectedConfirmedShare: false }]);
  });

  it('offers nothing once something of it was handed over', async () => {
    const delivered = settledOne({
      pieces: [{ specId: 'b', total: 1, shares: [shareOf(HUA, 'i2', 1, { status: S.DELIVERED })] }],
    });
    const t = await render(FailDialogComponent, failData({ bundles: [delivered] }));
    expect(t.button('整套標成失敗')?.disabled).toBe(true);
  });
});

describe('提前下單 and 整套推進', () => {
  const full = openOne({
    id: 'bd2',
    number: 2,
    unclaimed: 0,
    fallAmount: 0n,
    pieces: [{ specId: 'b', total: 1, shares: [shareOf(HUA, 'z')] }],
  });
  const data = (of: Partial<AdvanceDialogData> = {}): AdvanceDialogData => ({
    groupBuyId: 'g1',
    bundleIds: ['bd1', 'bd2'],
    order: true,
    numbers: new Map([
      ['bd1', 1],
      ['bd2', 2],
    ]),
    read: reads([openOne(), full]),
    advance: vi.fn(async () => ({})),
    ...of,
  });
  const lines = (el: HTMLElement) =>
    [...el.querySelectorAll('[data-testid="order-line"]')].map((l) => l.textContent?.trim());

  it('lists what falls to each owner and sends what was seen', async () => {
    const d = data();
    const t = await render(AdvanceDialogComponent, d);
    expect(t.el.querySelector('h3')?.textContent).toBe('現在就下單？');
    expect(t.el.textContent).toContain(
      '團購還沒截止。下單之後，這幾套不能再認領、不能取消認領、也不能換主人。',
    );
    expect(lines(t.el)).toEqual([
      '第 1 套：還有 2 個沒有人認領（A 款、C 款），會歸主人「小美」，NT$660。',
      '第 2 套：1 個都有人認領。',
    ]);
    await t.click('下單，2 個歸主人');
    expect(calls(d.advance)[0]).toMatchObject({
      groupBuyId: 'g1',
      fromStatus: S.UNORDERED,
      toStatus: S.ORDERED,
      bundles: [
        { bundleId: 'bd1', specIds: [], seen: { ownerUserId: 'u-mei', fallAmount: 660n } },
        { bundleId: 'bd2', specIds: [] },
      ],
    });
  });

  it('after a CONFLICT draws the new figures and sends them only on another press', async () => {
    const advance = vi.fn().mockRejectedValueOnce(conflict('小美')).mockResolvedValue({});
    const swapped = openOne({
      fallAmount: 500n,
      pieces: [{ specId: 'c', total: 1, unclaimed: 1 }],
    });
    const t = await render(
      AdvanceDialogComponent,
      data({ advance, bundleIds: ['bd1'], read: reads([openOne()], [swapped]) }),
    );
    await t.click('下單，2 個歸主人');
    expect(advance).toHaveBeenCalledTimes(1);
    expect(t.text('flow-notice')).toContain('剛剛有變動，請再確認一次');
    expect(lines(t.el)[0]).toContain('NT$500');
    await t.click('下單，1 個歸主人');
    expect(calls(advance)[1].bundles[0].seen.fallAmount).toBe(500n);
  });

  it.each([
    [['bd1'], 'true', 1],
    [['bd1', 'bd3'], null, 0],
  ])(
    'opened with %s, selects the stop of the goods only for a single bundle',
    async (bundleIds, pressed, sent) => {
      const at = (id: string) =>
        settledOne({
          id,
          orderedAt: { seconds: 2n },
          pieces: [{ specId: 'a', total: 1, shares: [shareOf(HUA, id, 1, { status: S.ORDERED })] }],
        });
      const d = data({ order: false, bundleIds, read: reads([at('bd1'), at('bd3')]) });
      const t = await render(AdvanceDialogComponent, d);
      expect(
        t.el.querySelector(`button[data-status="${S.ORDERED}"]`)?.getAttribute('aria-pressed'),
      ).toBe(pressed);
      t.button('改成海外抵達')?.click();
      await t.settle();
      expect(calls(d.advance)).toHaveLength(sent);
      if (sent) {
        expect(calls(d.advance)[0]).toMatchObject({
          fromStatus: S.ORDERED,
          toStatus: S.ARRIVED_OVERSEAS,
          bundles: [{ bundleId: 'bd1', specIds: [] }],
        });
      }
    },
  );

  it('moves ticked sub-items of ordered bundles, and offers no 失敗', async () => {
    const ordered = settledOne({
      orderedAt: { seconds: 2n },
      pieces: [
        { specId: 'a', total: 1, shares: [shareOf(HUA, 'x', 1, { status: S.ORDERED })] },
        { specId: 'b', total: 1, shares: [shareOf(HUA, 'y', 1, { status: S.ORDERED })] },
      ],
    });
    const d = data({ order: false, bundleIds: ['bd1'], read: reads([ordered]) });
    const t = await render(AdvanceDialogComponent, d);
    must(t.el.querySelector<HTMLButtonElement>(`button[data-status="${S.ORDERED}"]`)).click();
    await t.settle();
    expect(t.el.querySelector(`[data-to="${S.FAILED}"]`)).toBeNull();
    const second = t.el.querySelectorAll<HTMLInputElement>('.pieces input')[1];
    second.click();
    await t.settle();
    await t.click('改成海外抵達');
    expect(calls(d.advance)[0].bundles).toEqual([
      { bundleId: 'bd1', specIds: ['a'], seen: undefined },
    ]);
  });
});

async function setup(bundles: Bundle[] | Error, archived = false) {
  const groupBuys = {
    getGroupBuy: vi.fn(async () => ({
      groupBuy: create(GroupBuySchema, { effectiveStatus: LifecycleStatus.OPEN }),
      products: [BOX],
    })),
    listBundles: vi.fn(async () => {
      if (bundles instanceof Error) throw bundles;
      return bundles;
    }),
  };
  TestBed.configureTestingModule({
    providers: [
      { provide: GroupBuyService, useValue: groupBuys },
      {
        provide: ManagerService,
        useValue: {
          listCosts: vi.fn(async () => ({ costs: [{ shareConfirmedAt: { seconds: 1n } }] })),
        },
      },
      { provide: FavoritesService, useValue: {} },
    ],
  });
  const fixture = TestBed.createComponent(BundleSectionComponent);
  fixture.componentRef.setInput('groupBuyId', 'g1');
  fixture.componentRef.setInput('archived', archived);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    for (let i = 0; i < 5; i++) await Promise.resolve();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const buttons = () =>
    [...el.querySelectorAll('button')].map(
      (b) => b.getAttribute('aria-label') ?? b.textContent?.trim(),
    );
  const open = async () => {
    must(el.querySelector<HTMLButtonElement>('[aria-expanded]')).click();
    await settle();
  };
  const lines = () =>
    [...el.querySelectorAll('[data-testid="bundle-line"]')].map((r) =>
      [...r.children]
        .slice(0, 4)
        .map((c) => c.textContent?.replace(/\s+/g, ' ').trim())
        .join('|'),
    );
  const reload = async () => {
    await (fixture.componentInstance as unknown as { load(): Promise<void> }).load();
    await settle();
  };
  return { el, buttons, open, lines, groupBuys, settle, reload };
}

describe('the bundles on 到貨進度', () => {
  it('shows each bundle with its owner, claims and what would fall', async () => {
    const t = await setup([openOne()]);
    expect(t.el.querySelector('h4')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      '第 1 套 主人 小美 · 認領 2 / 4 · 沒人認領 2 個歸主人開放認領',
    );
    expect(t.el.textContent).toContain('已開 1 / 最多 4 套');
    await t.open();
    expect(t.lines()).toContain('C 款 ×1|—|還沒有人認領|');
    expect(t.el.querySelector('[data-testid="owner-total"]')?.textContent?.trim()).toBe(
      '主人「小美」在這一套：自己認領 NT$220，沒人認領的 NT$660，共 NT$880',
    );
  });

  it('draws two fallen lines of one piece as two rows', async () => {
    const two = settledOne({
      pieces: [
        {
          specId: 'a',
          total: 2,
          shares: [
            shareOf(MEI, 'f1', 1, { fallback: true }),
            shareOf(MEI, 'f2', 1, { fallback: true }),
          ],
        },
      ],
    });
    const t = await setup([two]);
    await t.open();
    expect(t.lines()).toEqual([
      'A 款 ×1|NT$220|小美 歸主人|未下單',
      'A 款 ×1|NT$220|小美 歸主人|未下單',
    ]);
  });

  it('moves a row with its line, also between two fallen lines of one piece', async () => {
    const fallen = (order: string[]) =>
      settledOne({
        pieces: [
          {
            specId: 'a',
            total: 3,
            shares: order.map((id) => shareOf(MEI, id, id === 'f1' ? 1 : 2, { fallback: true })),
          },
        ],
      });
    const bundles = [fallen(['f1', 'f2'])];
    const t = await setup(bundles);
    await t.open();
    const [first, second] = t.el.querySelectorAll('[data-testid="bundle-line"]');
    bundles[0] = fallen(['f2', 'f1']);
    await t.reload();
    const after = t.el.querySelectorAll('[data-testid="bundle-line"]');
    expect(after[0]).toBe(second);
    expect(after[1]).toBe(first);
  });

  it('says 整單結算 for a line without an amount', async () => {
    const share = { ...shareOf(HUA, 'x'), unitPrice: undefined, amount: undefined };
    const t = await setup([openOne({ pieces: [{ specId: 'b', total: 1, shares: [share] }] })]);
    await t.open();
    expect(t.lines()[0]).toContain('|整單結算|');
  });

  it('names the stops once above the cards, and says the state of one with no pieces', async () => {
    const t = await setup([openOne()]);
    const names = t.el.querySelectorAll('ui-station-names');
    expect(names).toHaveLength(1);
    expect([...names[0].children].map((c) => c.textContent)).toEqual([
      '下單完成',
      '海外抵達',
      '海外發送',
      '國內抵達',
      '發送完成',
    ]);
    const cells = () => t.el.querySelector('ui-stations')?.getAttribute('aria-label');
    expect(cells()).toBe('未下單');
    TestBed.resetTestingModule();
    const failed = await setup([settledOne({ failedAt: { seconds: 3n } })]);
    expect(failed.el.querySelector('ui-stations')?.getAttribute('aria-label')).toBe('失敗');
    TestBed.resetTestingModule();
    const ordered = await setup([
      settledOne({
        orderedAt: { seconds: 2n },
        pieces: [{ specId: 'b', total: 1, shares: [shareOf(HUA, 'i2', 1, { status: S.ORDERED })] }],
      }),
    ]);
    expect(ordered.el.querySelector('ui-stations')?.getAttribute('aria-label')).toBe('下單完成 1');
  });

  it('marks the cells of a line, which a phone lays out on two rows', async () => {
    const t = await setup([openOne()]);
    await t.open();
    const line = t.el.querySelector('[data-testid="bundle-line"]');
    expect([...(line?.children ?? [])].map((c) => c.classList[c.classList.length - 1])).toEqual([
      'piece',
      'amount',
      'who',
      'status',
      'act',
    ]);
  });

  it('heads the column of claimers 認領人', async () => {
    const t = await setup([openOne()]);
    await t.open();
    const heads = [...t.el.querySelectorAll('.pieces thead th')].map((h) => h.textContent?.trim());
    expect(heads).toEqual(['子項目', '金額', '認領人', '狀態', '操作']);
  });

  it('keeps 整套標成失敗 last in its row, marked to stand at the far end', async () => {
    const t = await setup([openOne()]);
    const fail = must(t.el.querySelector('[aria-label="整套標成失敗：公仔盒 第 1 套"]'));
    expect(fail.matches('.card .actions > .fail:last-child')).toBe(true);
  });

  it('offers no write on the rows of an archived group buy', async () => {
    const bundles = () => [
      settledOne(),
      settledOne({ id: 'bd2', number: 2, orderedAt: { seconds: 2n } }),
    ];
    const t = await setup(bundles(), true);
    await t.open();
    expect(t.lines().length).toBeGreaterThan(0);
    expect(t.buttons()).toEqual(['收起子項目：公仔盒 第 1 套', '看子項目：公仔盒 第 2 套']);
    TestBed.resetTestingModule();
    const live = await setup(bundles());
    await live.open();
    expect(live.buttons().some((b) => b?.startsWith('移給別人'))).toBe(true);
    expect(live.buttons()).toContain('推進：公仔盒 第 2 套');
  });

  it('offers what the state allows', async () => {
    const t = await setup([openOne()]);
    expect(t.buttons()).toEqual([
      '開新的一套：公仔盒',
      '看子項目：公仔盒 第 1 套',
      '換主人：公仔盒 第 1 套',
      '提前下單：公仔盒 第 1 套',
      '整套標成失敗：公仔盒 第 1 套',
    ]);
    TestBed.resetTestingModule();
    const ordered = await setup([settledOne({ orderedAt: { seconds: 2n } })]);
    expect(ordered.buttons()).toContain('推進：公仔盒 第 1 套');
    expect(ordered.buttons()).not.toContain('換主人：公仔盒 第 1 套');
    await ordered.open();
    expect(ordered.buttons().some((b) => b?.startsWith('移給別人'))).toBe(false);
    TestBed.resetTestingModule();
    const settled = await setup([
      settledOne({
        pieces: [
          { specId: 'b', total: 1, shares: [shareOf(HUA, 'i2', 1, { status: S.UNORDERED })] },
        ],
      }),
    ]);
    await settled.open();
    expect(settled.buttons()).toContain('移給別人：公仔盒 第 1 套 「小華」的B 款');
    expect(settled.buttons()).toContain('整套下單：公仔盒 第 1 套');
    TestBed.resetTestingModule();
    const archived = await setup([openOne()], true);
    expect(archived.buttons()).toEqual(['看子項目：公仔盒 第 1 套']);
  });

  it('gives 換主人 the bundle, so its other claimers are offered', async () => {
    const t = await setup([openOne()]);
    const dialog = TestBed.inject(UiDialog);
    const open = vi.spyOn(dialog, 'open').mockReturnValue({ closed: NEVER } as never);
    must(t.el.querySelector<HTMLButtonElement>('[aria-label="換主人：公仔盒 第 1 套"]')).click();
    const data = open.mock.calls[0][1]?.data as OwnerDialogData;
    TestBed.resetTestingModule();
    const owner = await render(OwnerDialogComponent, data);
    expect(
      [...owner.el.querySelectorAll('[role="radiogroup"] ui-choice')].map((r) =>
        r.textContent?.trim(),
      ),
    ).toEqual(['小華\u30001 個']);
  });

  it('gives the fail dialog a read of its own, asked for when it opens', async () => {
    const t = await setup([openOne()]);
    const dialog = TestBed.inject(UiDialog);
    const open = vi.spyOn(dialog, 'open').mockReturnValue({ closed: NEVER } as never);
    must(
      t.el.querySelector<HTMLButtonElement>('[aria-label="整套標成失敗：公仔盒 第 1 套"]'),
    ).click();
    const data = open.mock.calls[0][1]?.data as FailDialogData;
    t.groupBuys.listBundles.mockResolvedValueOnce([settledOne()]);
    const read = await data.read();
    expect(t.groupBuys.listBundles).toHaveBeenCalledTimes(2);
    expect(read.bundles[0].settledAt).toBeDefined();
    expect(read.confirmedShare).toBe(true);
  });

  it('says when no bundle was opened, and when they could not be read', async () => {
    const none = await setup([]);
    expect(none.el.textContent).toContain('還沒有人開套');
    TestBed.resetTestingModule();
    const failed = await setup(new ConnectError('', Code.Unavailable));
    expect(failed.el.querySelector('ui-load-error')).not.toBeNull();
  });
});
