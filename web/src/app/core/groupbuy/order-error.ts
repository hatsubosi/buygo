import { ConnectError } from '@connectrpc/connect';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { serverText } from '../../shared/utils/rpc-error';

/** The machine-readable part of an order error (A-17 ErrorDetail). */
export interface OrderErrorDetail {
  /** A-17 reason, e.g. QUANTITY_EXCEEDED; empty when the error has none. */
  reason: string;
  specId: string;
  /** What is still available, for QUANTITY_EXCEEDED. */
  remaining: number;
}

/** The ErrorDetail an RPC error carries, or undefined when it has none. */
export function orderErrorDetail(err: unknown): OrderErrorDetail | undefined {
  if (!(err instanceof ConnectError)) return undefined;
  const d = err.findDetails(ErrorDetailSchema)[0];
  return d ? { reason: d.reason, specId: d.specId, remaining: d.remaining } : undefined;
}

/**
 * The message to show next to the failed action (frontend.md 錯誤). A
 * quantity error says how many are left (QUANTITY_EXCEEDED); every other
 * error shows the server's message, which is written for users.
 */
export function orderErrorMessage(err: unknown): string {
  const d = orderErrorDetail(err);
  if (d?.reason === 'QUANTITY_EXCEEDED') {
    return d.remaining > 0 ? `數量不足，還剩 ${d.remaining} 個` : '數量不足，已經沒有了';
  }
  if (err instanceof ConnectError) return serverText(err);
  return '發生錯誤，請稍後再試';
}
