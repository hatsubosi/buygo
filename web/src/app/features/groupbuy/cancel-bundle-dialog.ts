import type { Observable } from 'rxjs';

import type { Order, OwnedBundle } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import type { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { bundleErrorMessage } from '../../core/groupbuy/order-error';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import type { UiDialog } from '../../shared/ui/dialog/dialog.service';

/** What a cancel came to: the order as it is now, or gone with the bundle. */
export interface CancelledBundle {
  order?: Order;
  cancelled: boolean;
}

/**
 * Asks before the owner gives up their bundle (BD-21) and does it. `done`
 * gets the answer; `refused` runs after a refusal, so the screen behind can
 * read what changed. Emits when the dialog has closed.
 */
export function confirmCancelBundle(
  dialogs: UiDialog,
  groupBuys: GroupBuyService,
  order: Order,
  owned: OwnedBundle,
  done: (result: CancelledBundle) => void,
  refused: () => void,
): Observable<unknown> {
  const claimed = order.items
    .filter((i) => i.bundleId === owned.bundleId && !i.bundleFallback)
    .reduce((n, i) => n + i.quantity, 0);
  // Nothing else on the order and no other bundle to own: it goes too (OR-13).
  const last =
    order.bundles.length === 1 && order.items.every((i) => i.bundleId === owned.bundleId);
  return dialogs.open(UiConfirmDialog, {
    data: {
      title: `取消第 ${owned.number} 套？`,
      body:
        (claimed > 0 ? `你認領的 ${claimed} 個也會一起取消。` : '') +
        (last ? '你的訂單沒有其他商品，會一起取消。' : ''),
      action: '取消這一套',
      run: async () => {
        try {
          done(await groupBuys.cancelMyBundle(owned.bundleId));
        } catch (err) {
          refused();
          throw new Error(
            bundleErrorMessage(err, {
              piece: () => '',
              number: () => owned.number,
              max: undefined,
            }),
            { cause: err },
          );
        }
      },
    },
  }).closed;
}
