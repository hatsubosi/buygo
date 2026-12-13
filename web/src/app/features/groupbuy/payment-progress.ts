import {
  PaymentRecordStatus,
  type Payment,
  type PaymentSummary,
} from '../../core/api/gen/buygo/v1/common_pb';
import { formatTwd } from '../../core/groupbuy/money-format';

/**
 * What a member still has to do about money (A-15): a report the organizer
 * has not confirmed yet is not asked for again, so nobody pays twice. The
 * payable amount and the payment status stay the server's.
 */
export interface PaymentProgress {
  /** Owed and not reported yet: the server's difference less what waits. */
  left: bigint;
  /** 已回報 NT$924，等主辦人確認; empty when nothing owed is waiting. */
  reported: string;
  /** Everything owed is reported; there is nothing to do but wait. */
  waiting: boolean;
  /** 上一筆 NT$924 被退回：沒收到; only while something is still to pay. */
  rejected: string;
}

export function paymentProgress(
  summary: PaymentSummary | undefined,
  payments: readonly Payment[] = [],
): PaymentProgress {
  const owed = summary?.difference ?? 0n;
  const pending = summary?.pendingAmount ?? 0n;
  const left = owed > pending ? owed - pending : 0n;
  const reported = owed > 0n && pending > 0n;
  return {
    left,
    reported: reported ? `已回報 ${formatTwd(pending)}，等主辦人確認` : '',
    waiting: reported && left === 0n,
    rejected: left > 0n ? rejectedLine(payments) : '',
  };
}

/** The newest record, when the organizer sent it back. */
function rejectedLine(payments: readonly Payment[]): string {
  let newest: Payment | undefined;
  for (const p of payments) {
    if (!newest || (p.createdAt?.seconds ?? 0n) > (newest.createdAt?.seconds ?? 0n)) newest = p;
  }
  if (newest?.status !== PaymentRecordStatus.REJECTED) return '';
  const reason = newest.rejectReason ? `：${newest.rejectReason}` : '';
  return `上一筆 ${formatTwd(newest.amount)} 被退回${reason}`;
}

/** The line beside the pay form's title: what is left, or that all is reported. */
export function payFormLine(
  summary: PaymentSummary | undefined,
  /** Changing a report that waits: its own amount is part of what is due. */
  editing: boolean,
): { text: string; tone: 'warn' | 'info' } | null {
  const owed = summary?.difference ?? 0n;
  if (owed <= 0n) return null;
  const p = paymentProgress(summary);
  if (editing || !p.reported) return { text: `目前應補 ${formatTwd(owed)}`, tone: 'warn' };
  if (p.waiting) return { text: p.reported, tone: 'info' };
  return { text: `還要付 ${formatTwd(p.left)}（${p.reported}）`, tone: 'warn' };
}
