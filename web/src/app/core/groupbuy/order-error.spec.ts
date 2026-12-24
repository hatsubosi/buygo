import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it } from 'vitest';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { bundleErrorMessage, orderErrorDetail, orderErrorMessage } from './order-error';

function withDetail(reason: string, remaining = 0) {
  return new ConnectError('數量不足', Code.ResourceExhausted, undefined, [
    {
      desc: ErrorDetailSchema,
      value: create(ErrorDetailSchema, { reason, specId: 's1', remaining }),
    },
  ]);
}

describe('order errors', () => {
  it('reads the reason, spec and what is left', () => {
    expect(orderErrorDetail(withDetail('QUANTITY_EXCEEDED', 2))).toEqual({
      reason: 'QUANTITY_EXCEEDED',
      specId: 's1',
      remaining: 2,
    });
    expect(orderErrorDetail(new ConnectError('x', Code.InvalidArgument))).toBeUndefined();
    expect(orderErrorDetail(new Error('x'))).toBeUndefined();
  });

  it('says how many are left on a quantity error', () => {
    expect(orderErrorMessage(withDetail('QUANTITY_EXCEEDED', 2))).toBe('數量不足，還剩 2 個');
    expect(orderErrorMessage(withDetail('QUANTITY_EXCEEDED', 0))).toBe('數量不足，已經沒有了');
  });

  it('shows the server message otherwise', () => {
    expect(orderErrorMessage(withDetail('PER_PERSON_LIMIT'))).toBe('數量不足');
    expect(orderErrorMessage(new ConnectError('請選擇取貨方式', Code.InvalidArgument))).toBe(
      '請選擇取貨方式',
    );
    expect(orderErrorMessage(new Error('boom'))).toBe('發生錯誤，請稍後再試');
  });
});

describe('refusals on a bundle', () => {
  const names = { piece: () => 'A 款', number: () => 2, max: 4 };
  const refused = (reason: string, bundleId = 'b2', text = '伺服器的話') =>
    new ConnectError(text, Code.FailedPrecondition, undefined, [
      {
        desc: ErrorDetailSchema,
        value: create(ErrorDetailSchema, { reason, specId: 's1', bundleId }),
      },
    ]);

  it.each([
    ['QUANTITY_EXCEEDED', 'A 款剛剛被認領了。'],
    ['BUNDLE_SETTLED', '第 2 套已經結算，不能再改。'],
    ['BUNDLE_LIMIT', '已經開滿 4 套了。'],
    ['CONFLICT', '剛剛有人改過，請再看一次。'],
    ['BUNDLE_OWNER', '伺服器的話'],
    ['NOT_OPEN', '伺服器的話'],
  ])('says %s as the member is to read it', (reason, words) => {
    expect(bundleErrorMessage(refused(reason), names)).toBe(words);
  });

  it('names the bundle only when the detail has one', () => {
    expect(orderErrorDetail(refused('BUNDLE_SETTLED'))?.bundleId).toBe('b2');
    expect(orderErrorDetail(refused('BUNDLE_SETTLED', ''))).not.toHaveProperty('bundleId');
    expect(bundleErrorMessage(refused('QUANTITY_EXCEEDED', ''), names)).toBe(
      orderErrorMessage(refused('QUANTITY_EXCEEDED', '')),
    );
  });

  it('has words for a piece and a bundle it cannot name', () => {
    const unknown = { piece: () => '', number: () => undefined, max: undefined };
    expect(bundleErrorMessage(refused('QUANTITY_EXCEEDED'), unknown)).toBe(
      '這個子項目剛剛被認領了。',
    );
    expect(bundleErrorMessage(refused('BUNDLE_SETTLED'), unknown)).toBe(
      '這一套已經結算，不能再改。',
    );
  });
});
