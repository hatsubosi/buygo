import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
  UserRefSchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  RegistrationItemSchema,
  RegistrationSchema,
  type Registration,
  type RegistrationItem,
} from '../../core/api/gen/buygo/v1/event_pb';
import { checkinCodeOf, checkinMoney, checkinUrl, lastRecorded } from './checkin-view';

interface Init {
  items?: RegistrationItem[];
  discount?: bigint;
  summary?: Registration['summary'];
  payments?: Registration['payments'];
}

function reg(init: Init = {}): Registration {
  return create(RegistrationSchema, { id: 'r1', eventId: 'e1', ...init });
}

describe('checkinUrl', () => {
  it('is the site address, /checkin/ and the code', () => {
    expect(checkinUrl('https://buygo.example', 'abc_DEF-123')).toBe(
      'https://buygo.example/checkin/abc_DEF-123',
    );
    expect(checkinUrl('http://localhost:4200/', 'x')).toBe('http://localhost:4200/checkin/x');
  });
});

describe('lastRecorded', () => {
  it('takes the latest recorded item, its time in Taipei and who recorded it', () => {
    const r = reg({
      items: [
        create(RegistrationItemSchema, {
          itemName: '入場',
          attendedQuantity: 1,
          // 13:05 Taipei
          attendedAt: timestampFromDate(new Date('2026-12-20T05:05:00Z')),
          attendedBy: create(UserRefSchema, { displayName: '阿華' }),
        }),
        create(RegistrationItemSchema, {
          itemName: '午餐便當',
          attendedQuantity: 1,
          // 14:02 Taipei
          attendedAt: timestampFromDate(new Date('2026-12-20T06:02:00Z')),
          attendedBy: create(UserRefSchema, { displayName: '小安' }),
        }),
        create(RegistrationItemSchema, { itemName: '紀念骰子' }),
      ],
    });
    expect(lastRecorded(r)).toBe('最後登記 14:02 · 小安');
  });

  it('is empty before anything is recorded, and leaves out a missing recorder', () => {
    expect(lastRecorded(reg({ items: [create(RegistrationItemSchema, {})] }))).toBe('');
    const r = reg({
      items: [
        create(RegistrationItemSchema, {
          attendedAt: timestampFromDate(new Date('2026-12-20T06:02:00Z')),
        }),
      ],
    });
    expect(lastRecorded(r)).toBe('最後登記 14:02');
  });
});

describe('checkinMoney', () => {
  it('shows what is owed, the discount and pending records', () => {
    const m = checkinMoney(
      reg({
        discount: 50n,
        summary: create(PaymentSummarySchema, {
          payable: 480n,
          confirmedAmount: 300n,
          pendingAmount: 180n,
          difference: 180n,
          status: PaymentStatus.PARTIAL,
        }),
        payments: [
          create(PaymentSchema, { status: PaymentRecordStatus.CONFIRMED }),
          create(PaymentSchema, { status: PaymentRecordStatus.PENDING }),
          create(PaymentSchema, { status: PaymentRecordStatus.REJECTED }),
        ],
      }),
    );
    expect(m.status.label).toBe('部分付款');
    expect(m.payableLabel).toBe('應付（已扣多項目優惠 NT$50）');
    expect(m.payable).toBe('NT$480');
    expect(m.paid).toBe('NT$300');
    expect(m.balance).toEqual({ label: '應補', amount: 'NT$180' });
    expect(m.pending).toBe('1 筆 · NT$180');
    expect(m.owes).toBe(true);
  });

  it('says 應退 when overpaid, and nothing when settled', () => {
    const over = checkinMoney(
      reg({ summary: create(PaymentSummarySchema, { payable: 300n, difference: -100n }) }),
    );
    expect(over.payableLabel).toBe('應付');
    expect(over.balance).toEqual({ label: '應退', amount: 'NT$100' });
    expect(over.owes).toBe(false);
    const paid = checkinMoney(
      reg({ summary: create(PaymentSummarySchema, { payable: 300n, confirmedAmount: 300n }) }),
    );
    expect(paid.balance).toBeNull();
    expect(paid.pending).toBeNull();
    expect(paid.owes).toBe(false);
  });
});

describe('checkinCodeOf', () => {
  it('reads back the code of a link made by checkinUrl, from any site', () => {
    expect(checkinCodeOf(checkinUrl('https://buygo.example', 'a b/c'))).toBe('a b/c');
    expect(checkinCodeOf(' http://localhost:8020/checkin/code-123/ ')).toBe('code-123');
    expect(checkinCodeOf('https://buygo.example/checkin/code-123?x=1#top')).toBe('code-123');
  });

  it('is null for anything that is not a check-in link', () => {
    for (const text of [
      '',
      'code-123',
      'https://buygo.example/e/abc',
      'https://buygo.example/checkin/',
      'https://buygo.example/checkin/a/b',
      'https://buygo.example/x/checkin/abc',
      'ftp://buygo.example/checkin/abc',
      'https://buygo.example/checkin/%E0%A4%A',
    ]) {
      expect(checkinCodeOf(text), text).toBeNull();
    }
  });
});
