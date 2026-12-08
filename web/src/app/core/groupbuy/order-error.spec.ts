import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it } from 'vitest';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { orderErrorDetail, orderErrorMessage } from './order-error';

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
