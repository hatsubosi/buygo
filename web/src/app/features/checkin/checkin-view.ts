import { timestampDate } from '@bufbuild/protobuf/wkt';
import { PaymentRecordStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Registration } from '../../core/api/gen/buygo/v1/event_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import type { UiTagTone } from '../../shared/ui/tag/tag';
import { formatTaipeiTime } from '../../shared/utils/taipei-time';
import { PAYMENT_STATUS } from '../groupbuy/my-order';

// 5-12: the check-in QR a registrant shows, and the page a manager opens by
// scanning it (canvases CheckinQR and Checkin).

/** What the QR holds: {site}/checkin/{code}. */
export function checkinUrl(origin: string, code: string): string {
  return `${origin.replace(/\/+$/, '')}/checkin/${encodeURIComponent(code)}`;
}

/**
 * 「最後登記 14:02 · 小安」: the time and recorder of the item recorded last
 * (no item name); '' when no item has been recorded.
 */
export function lastRecorded(r: Registration): string {
  let latest: { at: Date; by: string } | null = null;
  for (const item of r.items) {
    if (!item.attendedAt) continue;
    const at = timestampDate(item.attendedAt);
    if (!latest || at > latest.at) latest = { at, by: item.attendedBy?.displayName ?? '' };
  }
  if (!latest) return '';
  return `最後登記 ${formatTaipeiTime(latest.at)}${latest.by ? ` · ${latest.by}` : ''}`;
}

export interface CheckinMoney {
  status: { label: string; tone: UiTagTone };
  /** 「應付（已扣多項目優惠 NT$50）」 or 「應付」 */
  payableLabel: string;
  payable: string;
  paid: string;
  /** 應補 / 應退 and the amount; null when settled. */
  balance: { label: string; amount: string } | null;
  /** 「1 筆 · NT$180」; null when nothing waits. */
  pending: string | null;
  /** Still owes money: 記一筆現場收款 is offered. */
  owes: boolean;
}

/** The payment block: payable, confirmed, the balance and pending records (GLOSSARY words). */
export function checkinMoney(r: Registration): CheckinMoney {
  const s = r.summary;
  const status =
    PAYMENT_STATUS[s?.status ?? PaymentStatus.UNPAID] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  const pending = r.payments.filter((p) => p.status === PaymentRecordStatus.PENDING);
  return {
    status,
    payableLabel: r.discount > 0n ? `應付（已扣多項目優惠 ${formatTwd(r.discount)}）` : '應付',
    payable: formatTwd(s?.payable ?? 0n),
    paid: formatTwd(s?.confirmedAmount ?? 0n),
    balance:
      diff > 0n
        ? { label: '應補', amount: formatTwd(diff) }
        : diff < 0n
          ? { label: '應退', amount: formatTwd(-diff) }
          : null,
    pending:
      pending.length > 0 ? `${pending.length} 筆 · ${formatTwd(s?.pendingAmount ?? 0n)}` : null,
    owes: diff > 0n,
  };
}
