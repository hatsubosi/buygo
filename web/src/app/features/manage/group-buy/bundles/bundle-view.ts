import { create, type MessageInitShape } from '@bufbuild/protobuf';

import {
  type BundleSeen,
  BundleSeenSchema,
  ErrorDetailSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type AdvanceBundlesRequestSchema,
  type Bundle,
  type BundleShare,
  type ChangeBundleOwnerRequestSchema,
  type MoveBundleItemRequestSchema,
  OrderItemStatus as S,
  type PreviewBundleChangeResponse,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ConnectError } from '@connectrpc/connect';
import type { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import type { ContactDraft } from '../../../../core/groupbuy/order-draft';
import { contactInit } from '../../../../core/groupbuy/order-draft';
import { isOpen } from '../../../groupbuy/shop';

/**
 * Pure logic of the manager's screens for opened bundles: what is read, what a
 * manager saw of one (BundleSeen), the sentences of the dialogs and the
 * requests they send. Every amount comes from the server; only piece counts
 * are added up here.
 */

export interface BundleData {
  open: boolean;
  /** The bundle products, in the group buy's order. */
  products: Product[];
  /** Every opened bundle of them (ListBundles). */
  bundles: Bundle[];
}

/** The group buy's bundle products and every opened bundle, read together. */
export async function readBundles(
  groupBuys: GroupBuyService,
  groupBuyId: string,
): Promise<BundleData> {
  const [res, bundles] = await Promise.all([
    groupBuys.getGroupBuy(groupBuyId),
    groupBuys.listBundles(groupBuyId, ''),
  ]);
  return {
    open: !!res.groupBuy && isOpen(res.groupBuy, new Date()),
    products: res.products.filter((p) => p.bundle),
    bundles,
  };
}

export function pieceName(product: Product | undefined, specId: string): string {
  return product?.specs.find((s) => s.id === specId)?.name ?? '子項目';
}

export const bundleTitle = (b: Bundle): string => `第 ${b.number} 套`;

export const ownerName = (b: Bundle): string => b.owner?.displayName ?? '';

/** A person's name inside a sentence, set off from the Chinese around it. */
export const named = (name: string): string => `「${name}」`;

export interface Piece {
  specId: string;
  quantity: number;
}

/** What would fall to the owner of an unsettled bundle, or what fell of a settled one. */
export function fallenPieces(b: Bundle): Piece[] {
  const settled = !!b.settledAt || !!b.failedAt;
  return b.pieces
    .map((p) => ({
      specId: p.specId,
      quantity: settled ? sum(p.shares.filter((s) => s.fallback)) : p.unclaimed,
    }))
    .filter((p) => p.quantity > 0);
}

const sum = (shares: readonly BundleShare[]) => shares.reduce((n, s) => n + s.quantity, 0);

export const pieceCount = (pieces: readonly Piece[]): number =>
  pieces.reduce((n, p) => n + p.quantity, 0);

/** The bundle as this read gave it, for a write that has no preview. */
export function seenOf(b: Bundle): BundleSeen {
  return create(BundleSeenSchema, {
    bundleId: b.id,
    ownerUserId: b.owner?.userId ?? '',
    settled: !!b.settledAt,
    fallen: fallenPieces(b),
    fallAmount: b.fallAmount ?? 0n,
  });
}

/** Pieces in all, and how many of them somebody claimed. */
export function tally(b: Bundle): { claimed: number; total: number } {
  const total = b.pieces.reduce((n, p) => n + p.total, 0);
  const claimed = b.pieces.reduce((n, p) => n + sum(p.shares.filter((s) => !s.fallback)), 0);
  return { claimed, total };
}

/** How many different members claimed something of it. */
export function claimers(b: Bundle): number {
  const ids = b.pieces.flatMap((p) => p.shares.filter((s) => !s.fallback));
  return new Set(ids.map((s) => s.person?.userId)).size;
}

export function claimedByOwner(b: Bundle): number {
  const owner = b.owner?.userId;
  return b.pieces.reduce(
    (n, p) => n + sum(p.shares.filter((s) => !s.fallback && s.person?.userId === owner)),
    0,
  );
}

/** The members who claimed something of it, its owner left out, with how many each claimed. */
export function otherClaimers(b: Bundle): { userId: string; name: string; quantity: number }[] {
  const found = new Map<string, { userId: string; name: string; quantity: number }>();
  for (const share of b.pieces.flatMap((p) => p.shares)) {
    const userId = share.person?.userId;
    if (share.fallback || !userId || userId === b.owner?.userId) continue;
    const entry = found.get(userId) ?? {
      userId,
      name: share.person?.displayName ?? '',
      quantity: 0,
    };
    entry.quantity += share.quantity;
    found.set(userId, entry);
  }
  return [...found.values()];
}

export type BundleState = 'failed' | 'ordered' | 'settled' | 'open' | 'settling';

export function stateOf(b: Bundle, open: boolean): BundleState {
  if (b.failedAt) return 'failed';
  if (b.orderedAt) return 'ordered';
  if (b.settledAt) return 'settled';
  return open ? 'open' : 'settling';
}

export const STATE_LABELS: Record<BundleState, string> = {
  failed: '失敗',
  ordered: '已下單',
  settled: '已結算',
  open: '開放認領',
  settling: '正在結算',
};

/** 標成失敗 is offered while nothing of the bundle was handed over (BD-38). */
export function canFailBundle(b: Bundle): boolean {
  return !b.failedAt && !b.pieces.some((p) => p.shares.some((s) => s.status === S.DELIVERED));
}

/** Some opened bundle, other than `except`, is neither settled nor failed. */
export function hasUnsettled(bundles: readonly Bundle[], except = ''): boolean {
  return bundles.some((b) => b.id !== except && !b.settledAt && !b.failedAt);
}

/** The last sentence about a confirmed cost share: re-confirming needs every bundle settled (BD-35). */
export function shareTail(unsettled: boolean): string {
  return unsettled
    ? '要重新算，請等每一套都結算之後，再到費用頁取消分攤、重新確定。現在先不要取消：取消之後，要到那時才能再確定。'
    : '要重新算，請在這之後到費用頁取消分攤，再確定一次。';
}

export const shareStaysText = (name: string, unsettled: boolean): string =>
  `已經確定的分攤不會跟著移，仍然算在${named(name)}的帳上。${shareTail(unsettled)}`;

export const shareStillOwedText = (unsettled: boolean): string =>
  `已經確定的分攤仍然要付。${shareTail(unsettled)}`;

/** 開新的一套: what the new owner takes on, at worst. */
export const appointText = (name: string, number: number, worstCase: bigint): string =>
  `請${named(name)}當第 ${number} 套的主人。沒有人認領的會歸他，照他現在的價格最多 ${formatTwd(worstCase)}。` +
  '他會收到一封信，他的名稱會顯示給登入的人看。';

/** 換主人, from the preview: before settling nothing moves, after it the fallen pieces do. */
export function changeOwnerText(
  b: Bundle,
  to: string,
  preview: PreviewBundleChangeResponse,
): string {
  const from = named(preview.seen?.ownerName || ownerName(b));
  const next = named(to);
  const ask = `把${bundleTitle(b)}的主人從${from}換成${next}？`;
  const mail = `${next}會收到一封信，他的名稱會顯示給登入的人看。`;
  if (!preview.seen?.settled) {
    return `${ask}之後沒有人認領的會歸${next}，照他現在的價格最多 ${formatTwd(preview.worstCaseAmount)}。${mail}`;
  }
  const n = pieceCount(preview.seen.fallen);
  const moved = n
    ? `歸${from}的 ${n} 個會移到${next}的訂單：${from}的商品金額少 ${formatTwd(preview.giverAmount)}，${next}的多 ${formatTwd(preview.receiverAmount)}。`
    : `沒有歸${from}的子項目要移。`;
  const kept = claimedByOwner(b);
  return `${ask}${moved}${kept ? `${from}自己認領的 ${kept} 個留著。` : ''}${mail}`;
}

/** 移給別人, from the preview. The prices are named only where a line has one. */
export function moveText(o: {
  from: string;
  to: string;
  piece: string;
  quantity: number;
  giverAmount: bigint;
  receiverAmount: bigint;
  priced: boolean;
  fallen: boolean;
}): string {
  const from = named(o.from);
  const to = named(o.to);
  const was = o.priced ? (o.fallen ? `（歸給${from}時的價格）` : `（${from}認領時的價格）`) : '';
  const amounts = o.priced
    ? `${from}的商品金額少 ${formatTwd(o.giverAmount)}${was}，` +
      `${to}的多 ${formatTwd(o.receiverAmount)}（${to}現在的價格）。`
    : '整單結算，金額結算時才算。';
  return (
    `把${from}的 ${o.piece} ${o.quantity} 個移給${to}？` +
    `${amounts}${to}的名稱會顯示給登入的人看。`
  );
}

/** 標成失敗. */
export function failText(b: Bundle): string {
  const n = claimers(b);
  const who = n ? `，包含已經認領的 ${n} 個人` : '';
  return (
    `把${bundleTitle(b)}標成失敗？裡面每個子項目都會一起失敗${who}，都不收商品的錢。` +
    '不能復原，也不能只讓其中一個失敗。'
  );
}

/** One line of the confirmation before a bundle is ordered. */
export function orderLine(b: Bundle, product: Product | undefined): string {
  const fallen = fallenPieces(b);
  const n = pieceCount(fallen);
  if (!n) return `${bundleTitle(b)}：${tally(b).total} 個都有人認領。`;
  const names = fallen.map((p) => pieceName(product, p.specId)).join('、');
  const amount = formatTwd(b.fallAmount ?? 0n);
  return b.settledAt
    ? `${bundleTitle(b)}：歸主人${named(ownerName(b))} ${n} 個（${names}），${amount}。`
    : `${bundleTitle(b)}：還有 ${n} 個沒有人認領（${names}），會歸主人${named(ownerName(b))}，${amount}。`;
}

/** The pieces of the bundle with a line in status `from`; a piece still unclaimed counts as unordered. */
export function piecesAt(b: Bundle, from: S): Piece[] {
  if (b.failedAt) return [];
  return b.pieces
    .map((p) => ({
      specId: p.specId,
      quantity:
        sum(p.shares.filter((s) => s.status === from)) +
        (from === S.UNORDERED && !b.settledAt ? p.unclaimed : 0),
    }))
    .filter((p) => p.quantity > 0);
}

export interface AdvanceChoice {
  bundle: Bundle;
  /** Unticked pieces; always empty when leaving unordered. */
  skip: ReadonlySet<string>;
}

/** AdvanceBundles for the bundles as they were drawn (BD-33, BD-36). */
export function advanceRequest(
  groupBuyId: string,
  from: S,
  to: S,
  choices: readonly AdvanceChoice[],
): MessageInitShape<typeof AdvanceBundlesRequestSchema> {
  return {
    groupBuyId,
    fromStatus: from,
    toStatus: to,
    bundles: choices.map(({ bundle, skip }) => {
      const at = piecesAt(bundle, from);
      const kept = at.filter((p) => !skip.has(p.specId));
      return {
        bundleId: bundle.id,
        specIds: from === S.UNORDERED || kept.length === at.length ? [] : kept.map((p) => p.specId),
        seen: from === S.UNORDERED ? seenOf(bundle) : undefined,
      };
    }),
  };
}

/** The contact a write carries: only for somebody without an order. */
const contactFor = (preview: PreviewBundleChangeResponse, contact: ContactDraft) =>
  preview.receiverHasOrder ? undefined : contactInit(contact);

/** ChangeBundleOwner with what the preview gave; `warned` is that the share sentence was shown. */
export function changeOwnerRequest(
  userId: string,
  preview: PreviewBundleChangeResponse,
  contact: ContactDraft,
  warned: boolean,
): MessageInitShape<typeof ChangeBundleOwnerRequestSchema> {
  return {
    bundleId: preview.seen?.bundleId ?? '',
    userId,
    contact: contactFor(preview, contact),
    seen: preview.seen,
    expectedReceiverAmount: preview.receiverAmount,
    expectedConfirmedShare: warned,
  };
}

/** MoveBundleItem with what the preview gave; `warned` is that the share sentence was shown. */
export function moveRequest(
  orderItemId: string,
  quantity: number,
  toUserId: string,
  preview: PreviewBundleChangeResponse,
  contact: ContactDraft,
  warned: boolean,
): MessageInitShape<typeof MoveBundleItemRequestSchema> {
  return {
    orderItemId,
    quantity,
    toUserId,
    contact: contactFor(preview, contact),
    expectedFromUserId: preview.giverUserId,
    expectedOwnerUserId: preview.seen?.ownerUserId ?? '',
    expectedLineQuantity: preview.lineQuantity,
    expectedReceiverAmount: preview.receiverAmount,
    expectedGiverAmount: preview.giverAmount,
    expectedConfirmedShare: warned,
  };
}

/** The bundles a CONFLICT names as changed, or null when the error is no CONFLICT. */
export function conflictBundles(err: unknown): BundleSeen[] | null {
  if (!(err instanceof ConnectError)) return null;
  const detail = err.findDetails(ErrorDetailSchema)[0];
  return detail?.reason === 'CONFLICT' ? detail.bundles : null;
}

/** What closing or reopening the group buy does to its bundles (BD-14, BD-22). */
export function statusNotes(
  to: 'close' | 'reopen',
  bundles: readonly Bundle[],
  confirmedShare: boolean,
): string[] {
  const live = bundles.filter((b) => !b.failedAt);
  if (to === 'close') {
    const short = live.filter((b) => !b.settledAt && b.unclaimed > 0);
    const n = short.reduce((sum, b) => sum + b.unclaimed, 0);
    return short.length ? [`還有 ${short.length} 套沒認領滿，共 ${n} 個，會歸各自的主人。`] : [];
  }
  const back = live.filter((b) => b.settledAt && !b.orderedAt);
  if (!back.length) return [];
  const n = back.reduce((sum, b) => sum + pieceCount(fallenPieces(b)), 0);
  const notes = [
    `已結算、還沒下單的 ${back.length} 套會重新開放認領，歸主人的 ${n} 個先收回。` +
      '已經付清的主人會顯示應退；先不要退款，等下次截止結算完再看。',
  ];
  if (confirmedShare) notes.push('已經確定的分攤不會變。');
  return notes;
}
