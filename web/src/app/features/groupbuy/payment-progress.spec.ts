import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';

import {
  PaymentRecordStatus as R,
  PaymentSchema,
  PaymentSummarySchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import { payFormLine, paymentProgress } from './payment-progress';

const summary = (difference: bigint, pendingAmount = 0n) =>
  create(PaymentSummarySchema, { difference, pendingAmount });
const record = (status: R, seconds: bigint, rejectReason = '') =>
  create(PaymentSchema, { status, amount: 924n, rejectReason, createdAt: { seconds } });

describe('paymentProgress', () => {
  it('asks for nothing more once everything owed is reported', () => {
    expect(paymentProgress(summary(924n, 924n))).toEqual({
      left: 0n,
      reported: '已回報 NT$924，等主辦人確認',
      waiting: true,
      rejected: '',
    });
    expect(paymentProgress(summary(924n, 1000n)).left).toBe(0n);
  });

  it('asks for the rest of a partial report', () => {
    expect(paymentProgress(summary(924n, 300n))).toMatchObject({
      left: 624n,
      reported: '已回報 NT$300，等主辦人確認',
      waiting: false,
    });
  });

  it('is silent with nothing reported, settled or overpaid', () => {
    expect(paymentProgress(summary(924n))).toMatchObject({
      left: 924n,
      reported: '',
      waiting: false,
    });
    expect(paymentProgress(summary(0n, 50n))).toMatchObject({ left: 0n, waiting: false });
    expect(paymentProgress(summary(-50n)).left).toBe(0n);
    expect(paymentProgress(undefined)).toMatchObject({ left: 0n, waiting: false });
  });

  it('says why the newest report came back, until a newer one is sent', () => {
    const back = record(R.REJECTED, 5n, '沒收到');
    expect(paymentProgress(summary(924n), [record(R.CONFIRMED, 1n), back]).rejected).toBe(
      '上一筆 NT$924 被退回：沒收到',
    );
    expect(paymentProgress(summary(924n, 300n), [back, record(R.PENDING, 9n)]).rejected).toBe('');
    expect(paymentProgress(summary(0n), [back]).rejected).toBe('');
  });
});

describe('payFormLine', () => {
  it('says what is left, or that it is all reported', () => {
    expect(payFormLine(summary(85n), false)).toEqual({ text: '目前應補 NT$85', tone: 'warn' });
    expect(payFormLine(summary(85n, 25n), false)).toEqual({
      text: '還要付 NT$60（已回報 NT$25，等主辦人確認）',
      tone: 'warn',
    });
    expect(payFormLine(summary(85n, 85n), false)).toEqual({
      text: '已回報 NT$85，等主辦人確認',
      tone: 'info',
    });
    expect(payFormLine(summary(0n), false)).toBeNull();
  });

  it('keeps the whole amount while changing the report that waits', () => {
    expect(payFormLine(summary(85n, 85n), true)?.text).toBe('目前應補 NT$85');
  });
});
