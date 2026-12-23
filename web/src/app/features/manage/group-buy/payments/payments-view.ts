import { type Timestamp, timestampDate } from '@bufbuild/protobuf/wkt';
import {
  LifecycleStatus,
  PaymentRecordStatus,
  PaymentStatus,
  type PaymentTotals,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import { type Order, OrderFilter } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { accountDigits } from '../../../groupbuy/checkout';
import type { UiDueFigure } from '../../../../shared/ui/due/due';
import type { UiTagTone } from '../../../../shared/ui/tag/tag';
import { formatDateTime } from '../../../../shared/utils/local-time';
import { PAYMENT_METHOD_LABELS, PAYMENT_STATUS } from '../../../groupbuy/my-order';
import { registrantName, type Registrant } from '../../../../core/event/registrant-name';

/**
 * Pure helpers of 付款 (events reuse them). Every
 * amount comes from the server's order or registration; nothing is predicted.
 */

/** What a payment card is made of: an order, or an event registration. */
export type Payable = Pick<Order, 'id' | 'user' | 'summary' | 'payments'> &
  Pick<Registrant, 'walkIn' | 'walkInName'>;

/**
 * The filters, in order; 「全部」 is key 0 of filter_counts. The page opens on
 * 待確認 while a payment waits, and on 全部 when none does.
 */
export const PAYMENT_FILTERS: { filter: OrderFilter; label: string }[] = [
  { filter: OrderFilter.UNSPECIFIED, label: '全部' },
  { filter: OrderFilter.PAYMENT_PENDING, label: '待確認' },
  { filter: OrderFilter.NOT_FULLY_PAID, label: '未付清' },
  { filter: OrderFilter.OVERPAID, label: '應退' },
];

/** How long the search waits after the last keystroke before it reads. */
export const PAYMENT_SEARCH_DELAY_MS = 300;

/** What an empty list says per filter. */
export const EMPTY_TEXT: Record<number, string> = {
  [OrderFilter.PAYMENT_PENDING]: '沒有待確認的付款',
  [OrderFilter.NOT_FULLY_PAID]: '沒有未付清的訂單',
  [OrderFilter.OVERPAID]: '沒有需要退款的訂單',
  [OrderFilter.UNSPECIFIED]: '還沒有人下單',
};

export interface PendingRecord {
  id: string;
  /** The amount on screen; it is what ConfirmPayment is asked to match. */
  amount: bigint;
  amountText: string;
  /** 轉帳 / 現金 */
  method: string;
  last5: string;
  /**
   * The numbers to check, large: 「待確認・轉帳」 with the amount, then 後五碼
   * when the member gave it. A decided record is named by its method alone.
   */
  figures: UiDueFigure[];
  /** 「2026/11/14 20:14 回報」 or 「… 主辦人記錄」 */
  when: string;
  /** 「轉帳 NT$860・2026/11/14 20:14 回報」, for the reject dialog. */
  summary: string;
  /** 「確認 Mia 的 NT$860」 */
  confirmLabel: string;
  rejectLabel: string;
  /**
   * 「已確認」 or 「已退回」 for a record decided on this screen, which keeps
   * its row with no button (PaymentDecided); null while it waits.
   */
  done: { label: string; tone: UiTagTone } | null;
}

/** The words for a record decided on this screen (GLOSSARY 付款紀錄). */
const DECIDED: Record<number, { label: string; tone: UiTagTone }> = {
  [PaymentRecordStatus.CONFIRMED]: { label: '已確認', tone: 'done' },
  [PaymentRecordStatus.REJECTED]: { label: '已退回', tone: 'danger' },
};

export interface PaymentCard {
  id: string;
  name: string;
  /** 「部分付款・應補 NT$980」 */
  statusText: string;
  tone: UiTagTone;
  /** 「應付 NT$860・已付 NT$0」 */
  summary: string;
  records: PendingRecord[];
}

/** 「部分付款・應補 NT$980」; an overpaid order shows 「溢付・應退 NT$60」. */
export function statusText(order: Payable): { text: string; tone: UiTagTone } {
  const s = order.summary;
  const status = s?.status ?? PaymentStatus.UNPAID;
  const view = PAYMENT_STATUS[status] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  let text = view.label;
  if (status === PaymentStatus.PARTIAL && diff > 0n) text += `・應補 ${formatTwd(diff)}`;
  if (status === PaymentStatus.OVERPAID && diff < 0n) text += `・應退 ${formatTwd(-diff)}`;
  return { text, tone: view.tone };
}

/**
 * One card per order or registration, its records in the server's order: the
 * PENDING ones, and those in `decided` (confirmed or rejected on this screen),
 * which stay where they were so that nothing moves up under a second click.
 */
export function paymentCard(order: Payable, decided: ReadonlySet<string> = new Set()): PaymentCard {
  const name = registrantName(order);
  const s = order.summary;
  const status = statusText(order);
  const records = order.payments
    .filter((p) => p.status === PaymentRecordStatus.PENDING || decided.has(p.id))
    .map((p): PendingRecord => {
      const method = PAYMENT_METHOD_LABELS[p.method] ?? '';
      const amountText = p.amount < 0n ? `退款 ${formatTwd(-p.amount)}` : formatTwd(p.amount);
      const time = p.paidAt ? formatDateTime(timestampDate(p.paidAt)) : '';
      const when = [time, p.recordedByManager ? '主辦人記錄' : '回報'].filter(Boolean).join(' ');
      const done = DECIDED[p.status] ?? null;
      const last5 = accountDigits(p);
      const figures: UiDueFigure[] = [
        { label: done ? method : `待確認・${method}`, value: amountText },
      ];
      if (last5) figures.push({ label: '後五碼', value: last5, spaced: true });
      return {
        id: p.id,
        amount: p.amount,
        amountText,
        method,
        last5,
        figures,
        when,
        summary: `${method} ${amountText}・${when}`,
        confirmLabel: `確認 ${name} 的 ${amountText}`,
        rejectLabel: `退回 ${name} 的 ${amountText}`,
        done,
      };
    });
  return {
    id: order.id,
    name,
    statusText: status.text,
    tone: status.tone,
    summary: `應付 ${formatTwd(s?.payable ?? 0n)}・已付 ${formatTwd(s?.confirmedAmount ?? 0n)}`,
    records,
  };
}

/** One line of the 收款 block. */
export interface TotalsLine {
  key: 'pending' | 'confirmed' | 'unpaid' | 'overpaid' | 'payable';
  /** 「待確認 3 筆」 */
  label: string;
  /** 「NT$1,200」 */
  value: string;
  /** `warn` is amber (a payment waits), `sum` is the heavy total. */
  tone?: 'warn' | 'sum';
}

/** What the 收款 block of the 付款 board shows (frontend.md「付款確認」). */
export interface TotalsView {
  lines: TotalsLine[];
  /** The one line a phone shows closed: 「已確認 NT$1,200 · 應付合計 NT$3,000」. */
  phone: string;
}

/**
 * The 收款 block from the server's totals: 待確認 and 未付清 always, with
 * 0 while nothing is open; 應退 only when somebody is owed money back; 應付合計
 * last. Every amount is the server's.
 */
export function totalsView(t: PaymentTotals): TotalsView {
  const lines: TotalsLine[] = [
    {
      key: 'pending',
      label: `待確認 ${t.pendingCount} 筆`,
      value: formatTwd(t.pendingAmount),
      ...(t.pendingCount > 0 ? { tone: 'warn' as const } : {}),
    },
    { key: 'confirmed', label: '已確認', value: formatTwd(t.confirmedAmount) },
    { key: 'unpaid', label: `未付清 ${t.unpaidCount} 人`, value: formatTwd(t.unpaidAmount) },
  ];
  if (t.overpaidCount > 0) {
    lines.push({
      key: 'overpaid',
      label: `應退 ${t.overpaidCount} 人`,
      value: formatTwd(t.overpaidAmount),
    });
  }
  lines.push({ key: 'payable', label: '應付合計', value: formatTwd(t.payableTotal), tone: 'sum' });
  return {
    lines,
    phone: `已確認 ${formatTwd(t.confirmedAmount)} · 應付合計 ${formatTwd(t.payableTotal)}`,
  };
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** The 通知還沒付清的人 button; `used` while the server would refuse another one (24 hours). */
export interface RemindButton {
  used: boolean;
}

/** Null where there is no button: no mail on this site, a draft or an archived one. */
export function remindButton(
  source:
    | { mailEnabled: boolean; effectiveStatus: LifecycleStatus; unpaidRemindedAt?: Timestamp }
    | null
    | undefined,
  now = Date.now(),
): RemindButton | null {
  if (
    !source?.mailEnabled ||
    source.effectiveStatus === LifecycleStatus.DRAFT ||
    source.effectiveStatus === LifecycleStatus.ARCHIVED
  ) {
    return null;
  }
  const at = source.unpaidRemindedAt;
  return { used: !!at && now - timestampDate(at).getTime() < DAY_MS };
}

/** The toast after the button: letters go out a little later, to those who take mail. */
export function remindedText(count: number): string {
  return count > 0 ? `會寄通知信給 ${count} 人` : '沒有可以通知的人';
}
