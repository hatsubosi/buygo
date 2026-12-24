import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  ProposalSchema,
  ProposalStatus,
  ProxyFeeKind,
  type ProxySettingsSchema,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  canPropose,
  proposalErrors,
  proposalPhase,
  proposalRow,
  proxyFeeSentence,
  toProposalInput,
  type ProposalDraft,
} from './proposals';

const NOW = new Date('2026-12-24T00:00:00Z');

function gb(
  status: LifecycleStatus,
  proxy: MessageInitShape<typeof ProxySettingsSchema> = { proposalsOpen: true },
  deadline?: Date,
) {
  return create(GroupBuySchema, {
    effectiveStatus: status,
    settings: { proxy, deadline: deadline ? timestampFromDate(deadline) : undefined },
  });
}

const proposal = (o: MessageInitShape<typeof ProposalSchema> = {}) =>
  create(ProposalSchema, {
    id: 'p1',
    name: '限定玩偶',
    url: 'https://shop.example.com/1',
    priceOriginal: '12800',
    sourceCurrency: 'JPY',
    quantity: 3,
    status: ProposalStatus.PENDING,
    ...(o as object),
  });

describe('canPropose', () => {
  it('needs the switch and an open group buy before its deadline', () => {
    expect(canPropose(gb(LifecycleStatus.OPEN), NOW)).toBe(true);
    expect(canPropose(gb(LifecycleStatus.OPEN, {}), NOW)).toBe(false);
    expect(canPropose(gb(LifecycleStatus.CLOSED), NOW)).toBe(false);
    expect(canPropose(gb(LifecycleStatus.OPEN, undefined, new Date(+NOW - 1)), NOW)).toBe(false);
  });
});

describe('proxyFeeSentence', () => {
  it('says the fee of the settings, and nothing without one', () => {
    const say = (proxy: MessageInitShape<typeof ProxySettingsSchema>) =>
      proxyFeeSentence(gb(LifecycleStatus.OPEN, proxy));
    expect(say({ feeKind: ProxyFeeKind.FIXED, feeAmount: 100n })).toBe(
      '提出的商品每件另收代購費 NT$100',
    );
    expect(say({ feeKind: ProxyFeeKind.PERCENT, feePercent: '3' })).toBe(
      '提出的商品另收商品金額 3% 的代購費',
    );
    expect(say({ feeKind: ProxyFeeKind.NONE })).toBe('');
    expect(say({})).toBe('');
  });
});

describe('proposalRow', () => {
  it.each([
    [{ status: ProposalStatus.PENDING }, '待審核', 'selected'],
    [{ status: ProposalStatus.ACCEPTED }, '已接受', 'done'],
    [{ status: ProposalStatus.REJECTED }, '已拒絕', 'danger'],
    [{ status: ProposalStatus.ACCEPTED, cancelled: true }, '已取消', 'neutral'],
  ])('tags %o as %s', (fields, label, tone) => {
    expect(proposalRow(proposal(fields), 'open').tag).toEqual({ label, tone });
  });

  it('lets only a pending one be edited while open, and withdrawn until archived', () => {
    const buttons = (status: ProposalStatus, phase: 'open' | 'closed' | 'archived') => {
      const r = proposalRow(proposal({ status }), phase);
      return [r.canEdit, r.canWithdraw, r.closedNote];
    };
    expect(buttons(ProposalStatus.PENDING, 'open')).toEqual([true, true, false]);
    expect(buttons(ProposalStatus.PENDING, 'closed')).toEqual([false, true, true]);
    expect(buttons(ProposalStatus.PENDING, 'archived')).toEqual([false, false, false]);
    expect(buttons(ProposalStatus.ACCEPTED, 'open')).toEqual([false, false, false]);
    expect(buttons(ProposalStatus.REJECTED, 'closed')).toEqual([false, false, false]);
  });

  it('writes the price in the source currency, the link by its domain, the reason only when rejected', () => {
    const row = proposalRow(proposal({ rejectReason: '缺貨' }), 'open');
    expect(row.price).toBe('¥12,800 × 3');
    expect(row.link).toEqual({ href: 'https://shop.example.com/1', domain: 'shop.example.com' });
    expect(row.rejectReason).toBe('');
    const rejected = proposalRow(
      proposal({ status: ProposalStatus.REJECTED, rejectReason: '缺貨', url: '' }),
      'open',
    );
    expect(rejected.rejectReason).toBe('缺貨');
    expect(rejected.link).toBeUndefined();
  });
});

describe('proposalPhase', () => {
  it('is open, closed (also past the deadline) or archived', () => {
    expect(proposalPhase(gb(LifecycleStatus.OPEN), NOW)).toBe('open');
    expect(proposalPhase(gb(LifecycleStatus.OPEN, {}, new Date(+NOW - 1)), NOW)).toBe('closed');
    expect(proposalPhase(gb(LifecycleStatus.CLOSED), NOW)).toBe('closed');
    expect(proposalPhase(gb(LifecycleStatus.ARCHIVED), NOW)).toBe('archived');
  });
});

describe('proposalErrors (PX-03)', () => {
  const ok: ProposalDraft = {
    url: 'https://shop.example.com/1',
    name: '玩偶',
    specName: '',
    price: '12800',
    quantity: '1',
    note: '',
  };
  const errorOf = (o: Partial<ProposalDraft>) => proposalErrors({ ...ok, ...o });

  it('passes a complete draft, spaces around the text included', () => {
    expect(errorOf({})).toEqual({});
    expect(errorOf({ url: '  https://a.example/x  ', price: '0', quantity: '100,000' })).toEqual(
      {},
    );
  });

  it('asks for the link, the name, the price and the quantity', () => {
    expect(errorOf({ url: ' ', name: ' ', price: '', quantity: '' })).toEqual({
      url: '請填寫來源連結',
      name: '請填寫名稱',
      price: '請填寫原始價格',
      quantity: '請填 1 到 100,000 的整數',
    });
  });

  it('refuses what the server refuses', () => {
    expect(errorOf({ url: 'http://a.example' }).url).toBe('請填 https:// 開頭的網址');
    expect(errorOf({ url: `https://a.example/${'x'.repeat(1983)}` }).url).toBe(
      '來源連結最多 2000 字',
    );
    expect(errorOf({ url: `https://a.example/${'x'.repeat(1982)}` }).url).toBeUndefined();
    expect(errorOf({ name: '字'.repeat(101) }).name).toBe('名稱最多 100 字');
    expect(errorOf({ name: ` ${'字'.repeat(100)} ` }).name).toBeUndefined();
    expect(errorOf({ specName: '字'.repeat(51) }).specName).toBe('規格最多 50 字');
    expect(errorOf({ note: '字'.repeat(501) }).note).toBe('備註最多 500 字');
    expect(errorOf({ specName: '字'.repeat(50) }).specName).toBeUndefined();
    expect(errorOf({ note: '字'.repeat(500) }).note).toBeUndefined();
    for (const price of ['1.234', '-1', 'abc', '12345678901']) {
      expect(errorOf({ price }).price).toBe('請填數字，最多 2 位小數');
    }
    for (const quantity of ['0', '100001', '1.5', '-1']) {
      expect(errorOf({ quantity }).quantity).toBe('請填 1 到 100,000 的整數');
    }
  });

  it('sends trimmed text and plain numbers', () => {
    expect(
      toProposalInput({ ...ok, name: ' 玩偶 ', price: '１２,８００', quantity: ' ２ ' }),
    ).toMatchObject({ name: '玩偶', priceOriginal: '12800', quantity: 2 });
  });
});
