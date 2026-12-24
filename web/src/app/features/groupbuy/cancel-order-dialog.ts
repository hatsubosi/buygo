import type { Observable } from 'rxjs';

import type { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { orderErrorMessage } from '../../core/groupbuy/order-error';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import type { UiDialog } from '../../shared/ui/dialog/dialog.service';

/** What is asked before an order goes, however it goes. */
export const CANCEL_ORDER_CONFIRM = {
  title: '取消這張訂單？',
  body: '訂單與還沒確認的付款紀錄會一起刪除，不能復原；之後想買要重新下單。',
  action: '取消訂單',
};

/**
 * Asks before cancelling an order (OR-12) and cancels it: the order page's
 * 取消訂單 and the last step with every quantity at zero. Emits true once the
 * order is gone.
 */
export function confirmCancelOrder(
  dialogs: UiDialog,
  groupBuys: GroupBuyService,
  orderId: string,
): Observable<unknown> {
  return dialogs.open(UiConfirmDialog, {
    data: {
      ...CANCEL_ORDER_CONFIRM,
      run: async () => {
        try {
          await groupBuys.cancelOrder(orderId);
        } catch (err) {
          throw new Error(orderErrorMessage(err), { cause: err });
        }
      },
    },
  }).closed;
}
