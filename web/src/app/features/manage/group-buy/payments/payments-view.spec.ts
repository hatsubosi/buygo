import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  PaymentMethod,
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import { OrderFilter, OrderSchema } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { PAYMENT_FILTERS, paymentCard, statusText } from './payments-view';

const payment = (id: string, status: PaymentRecordStatus, extra = {}) =>
  create(PaymentSchema, {
    id,
    status,
    method: PaymentMethod.TRANSFER,
    amount: 860n,
    accountLast5: '31842',
    paidAt: timestampFromDate(new Date('2026-11-14T12:14:00Z')),
    ...extra,
  });

const order = (status: PaymentStatus, difference: bigint, payments = [payment('p1', 1)]) =>
  create(OrderSchema, {
    id: 'o1',
    user: create(UserRefSchema, { id: 'u1', displayName: 'Mia' }),
    payments,
    summary: create(PaymentSummarySchema, {
      status,
      difference,
      payable: 1980n,
      confirmedAmount: 1000n,
    }),
  });

describe('PAYMENT_FILTERS', () => {
  it('lists 全部, 待確認, 未付清, 應退 in that order', () => {
    expect(PAYMENT_FILTERS.map((f) => [f.label, f.filter])).toEqual([
      ['全部', OrderFilter.UNSPECIFIED],
      ['待確認', OrderFilter.PAYMENT_PENDING],
      ['未付清', OrderFilter.NOT_FULLY_PAID],
      ['應退', OrderFilter.OVERPAID],
    ]);
  });
});

describe('statusText', () => {
  it('adds 應補 to a partial payment and 應退 to an overpaid one', () => {
    expect(statusText(order(PaymentStatus.PARTIAL, 980n)).text).toBe('部分付款・應補 NT$980');
    expect(statusText(order(PaymentStatus.OVERPAID, -60n)).text).toBe('溢付・應退 NT$60');
    expect(statusText(order(PaymentStatus.UNPAID, 860n)).text).toBe('尚未付款');
    expect(statusText(order(PaymentStatus.PAID, 0n)).text).toBe('已付清');
  });
});

describe('paymentCard', () => {
  it('shows the server amounts and only the pending records', () => {
    const card = paymentCard(
      order(PaymentStatus.PARTIAL, 980n, [
        payment('p1', PaymentRecordStatus.PENDING),
        payment('p2', PaymentRecordStatus.CONFIRMED),
        payment('p3', PaymentRecordStatus.REJECTED),
        payment('p4', PaymentRecordStatus.PENDING, {
          amount: 300n,
          method: PaymentMethod.CASH,
          accountLast5: '',
          recordedByManager: true,
        }),
      ]),
    );
    expect(card.name).toBe('Mia');
    expect(card.summary).toBe('應付 NT$1,980・已付 NT$1,000');
    expect(card.records.map((r) => r.id)).toEqual(['p1', 'p4']);
    expect(card.records[0]).toMatchObject({
      amount: 860n,
      amountText: 'NT$860',
      method: '轉帳',
      last5: '31842',
      when: '2026/11/14 20:14 回報',
      confirmLabel: '確認 Mia 的 NT$860',
      rejectLabel: '退回 Mia 的 NT$860',
    });
    expect(card.records[1]).toMatchObject({ last5: '', when: '2026/11/14 20:14 主辦人記錄' });
    // The numbers to check: the amount named by its state and method, then the five digits.
    expect(card.records[0].figures).toEqual([
      { label: '待確認・轉帳', value: 'NT$860' },
      { label: '後五碼', value: '31842', spaced: true },
    ]);
    expect(card.records[1].figures).toEqual([{ label: '待確認・現金', value: 'NT$300' }]);
  });

  it('names a decided record by its method alone', () => {
    const card = paymentCard(
      order(PaymentStatus.PAID, 0n, [payment('p2', PaymentRecordStatus.CONFIRMED)]),
      new Set(['p2']),
    );
    expect(card.records[0].done?.label).toBe('已確認');
    expect(card.records[0].figures[0].label).toBe('轉帳');
  });

  it('has no records when nothing is pending', () => {
    expect(paymentCard(order(PaymentStatus.PAID, 0n, [])).records).toEqual([]);
  });
});
