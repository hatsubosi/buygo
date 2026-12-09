import { ConnectError } from '@connectrpc/connect';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { orderErrorDetail, orderErrorMessage } from '../groupbuy/order-error';

/** The event item an error is about (ErrorDetail.event_item_id), or undefined. */
export function registrationErrorItemId(err: unknown): string | undefined {
  if (!(err instanceof ConnectError)) return undefined;
  const id = err.findDetails(ErrorDetailSchema)[0]?.eventItemId;
  return id || undefined;
}

/**
 * The message to show next to a failed registration action (frontend.md 錯誤).
 * Built on orderErrorMessage (QUANTITY_EXCEEDED says how many are left; every
 * other error shows the server's message, which is written for users), with
 * BELOW_ATTENDED spelled out, since it is the one the page must explain (5-7).
 */
export function registrationErrorMessage(err: unknown): string {
  if (orderErrorDetail(err)?.reason === 'BELOW_ATTENDED') {
    return '已經有人到場，這個項目不能減到比已到的少，也不能取消報名';
  }
  return orderErrorMessage(err);
}
