import {
  PickupType,
  type GroupBuy,
  type Order,
  type OwnedBundle,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { needsNotice, pickupAtOrder } from './checkout';

/** How often the bundle screens look at the deadline again. */
export const BUNDLE_TICK_MS = 30_000;

/** Between the deadline and the settlement the page reads once more after this long. */
export const SETTLE_REREAD_MS = 60_000;

/**
 * Whether a claim has to go through the ordering steps first: the member has
 * no order here, has a notice to agree to or a pickup to choose. The server
 * takes none of them with a claim alone.
 */
export function needsCheckout(gb: GroupBuy, order: Order | undefined): boolean {
  if (!order || needsNotice(gb, order)) return true;
  return (
    pickupAtOrder(gb) && (order.pickup?.type ?? PickupType.UNSPECIFIED) === PickupType.UNSPECIFIED
  );
}

/**
 * What is written over a bundle that takes no more claims, or nothing while
 * it takes them. Settled while the group buy is open means it was ordered
 * early.
 */
export function bundleStateText(b: { failed: boolean; settled: boolean }, open: boolean): string {
  if (b.failed) return '這一套失敗，不收錢';
  if (b.settled) return open ? '主辦人已經下單，這一套不再收認領' : '已結算';
  return open ? '' : '正在結算';
}

/**
 * Why the owner cannot cancel their bundle, when nothing above it says so
 * already: once it is settled or the group buy has closed, its state does.
 */
export function cannotCancelText(owned: OwnedBundle, open: boolean): string {
  if (owned.canCancel || owned.settled || owned.ordered || !open) return '';
  return owned.othersClaimed
    ? '已經有人認領這一套，你不能退出。要換主人，請聯絡主辦人。'
    : '現在不能取消這一套，請聯絡主辦人。';
}
