import { timestampDate } from '@bufbuild/protobuf/wkt';

import {
  PaymentMethod,
  type Payment,
  type PaymentSettings,
  type PaymentSummary,
} from '../../core/api/gen/buygo/v1/common_pb';
import type { MyPayment } from '../../core/groupbuy/groupbuy.service';
import { MAX_AMOUNT, parseAmount } from '../../shared/utils/amount';
import { fromInput, toInput } from '../../shared/utils/local-time';
import { paymentProgress } from './payment-progress';

/** What the 回報付款 form holds; the amount and time stay text until sent. */
export interface PaymentDraft {
  method: PaymentMethod;
  accountLast5: string;
  /** Whole NT dollars, digits only. */
  amount: string;
  /** datetime-local value in the device's time zone. */
  paidAt: string;
}

export type PaymentField = keyof PaymentDraft;

/** What takes payments: a group buy or an event, both with PaymentSettings. */
export interface PaymentOwner {
  settings?: { payment?: PaymentSettings };
}

/** What is paid for: an order or a registration, with the server's summary. */
export interface PaidRecord {
  summary?: PaymentSummary;
  payments: readonly Payment[];
}

/** The methods this group buy (or event) accepts, transfer first (PY-05). */
export function acceptedMethods(gb: PaymentOwner): PaymentMethod[] {
  const p = gb.settings?.payment;
  const out: PaymentMethod[] = [];
  if (p?.transferEnabled) out.push(PaymentMethod.TRANSFER);
  if (p?.cashEnabled) out.push(PaymentMethod.CASH);
  return out;
}

/** The newest transfer the member reported on this order. */
function lastTransfer(payments: readonly Payment[]): Payment | undefined {
  let best: Payment | undefined;
  for (const p of payments) {
    if (p.method !== PaymentMethod.TRANSFER || !p.accountLast5 || p.recordedByManager) continue;
    const at = p.createdAt?.seconds ?? 0n;
    if (!best || at > (best.createdAt?.seconds ?? 0n)) best = p;
  }
  return best;
}

/**
 * A new report: the first accepted method, the last five digits used
 * before, what is still to pay (due and not reported yet) and now.
 */
export function newPayment(gb: PaymentOwner, order: PaidRecord, now: Date): PaymentDraft {
  const { left } = paymentProgress(order.summary);
  return {
    method: acceptedMethods(gb)[0] ?? PaymentMethod.UNSPECIFIED,
    accountLast5: lastTransfer(order.payments)?.accountLast5 ?? '',
    amount: left > 0n ? left.toString() : '',
    paidAt: toInput(now),
  };
}

/** A pending record to edit, as it was reported. */
export function editPayment(p: Payment): PaymentDraft {
  return {
    method: p.method,
    accountLast5: p.accountLast5,
    amount: p.amount.toString(),
    paidAt: p.paidAt ? toInput(timestampDate(p.paidAt)) : '',
  };
}

/** What is wrong with each field (PY-05); empty when it can be sent. */
export function paymentErrors(
  d: PaymentDraft,
  accepted: readonly PaymentMethod[],
  now: Date,
  /** The time the record being edited was stored with; kept when the field is untouched. */
  stored?: Date,
): Partial<Record<PaymentField, string>> {
  const out: Partial<Record<PaymentField, string>> = {};
  if (!accepted.includes(d.method)) out.method = '請選擇付款方式';
  if (d.method === PaymentMethod.TRANSFER && !/^\d{5}$/.test(d.accountLast5.trim())) {
    out.accountLast5 = d.accountLast5.trim() ? '後五碼是五個數字' : '請填寫後五碼';
  }
  const amount = parseAmount(d.amount);
  if (!d.amount.trim()) out.amount = '請填寫金額';
  else if (amount === null || amount === 0n) out.amount = '金額要是大於 0 的整數';
  else if (amount > MAX_AMOUNT) out.amount = '金額太大了';
  const at = fromInput(d.paidAt, undefined, stored);
  if (!at) out.paidAt = '請填寫付款時間';
  else if (at.getTime() > now.getTime()) out.paidAt = '付款時間不能晚於現在';
  return out;
}

/** The record to send; call only when paymentErrors is empty. */
export function toMyPayment(d: PaymentDraft, stored?: Date): MyPayment {
  const paidAt = fromInput(d.paidAt, undefined, stored);
  if (!paidAt) throw new Error('toMyPayment: the payment time is not valid');
  const amount = parseAmount(d.amount);
  if (amount === null) throw new Error('toMyPayment: the amount is not valid');
  return {
    method: d.method,
    accountLast5: d.method === PaymentMethod.TRANSFER ? d.accountLast5.trim() : undefined,
    amount,
    paidAt,
  };
}
