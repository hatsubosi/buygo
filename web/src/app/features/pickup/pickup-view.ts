import type { Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import type { QrDialogData } from '../event/checkin-qr/checkin-qr-dialog';

// The pickup QR a member shows at hand-over, and the page a manager opens by
// scanning it.

/** What the QR holds: {site}/pickup/{code}. */
export function pickupUrl(origin: string, code: string): string {
  return `${origin.replace(/\/+$/, '')}/pickup/${encodeURIComponent(code)}`;
}

/** The dialog's data for one of the member's own orders (it carries the code). */
export function pickupQrData(
  origin: string,
  order: Pick<Order, 'pickupCode' | 'groupBuyTitle' | 'user'>,
  groupBuyTitle = order.groupBuyTitle,
): QrDialogData {
  return {
    kind: 'pickup',
    dialogTitle: '取貨 QR',
    canvasLabel: '取貨 QR，取貨時給主辦人掃描',
    hint: '取貨時請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
    filePrefix: '取貨QR',
    url: pickupUrl(origin, order.pickupCode),
    subject: groupBuyTitle,
    name: order.user?.displayName ?? '',
    items: '',
  };
}
