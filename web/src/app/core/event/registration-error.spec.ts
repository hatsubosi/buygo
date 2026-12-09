import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it } from 'vitest';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { registrationErrorItemId, registrationErrorMessage } from './registration-error';

function withDetail(reason: string, remaining = 0) {
  return new ConnectError('server words', Code.FailedPrecondition, undefined, [
    {
      desc: ErrorDetailSchema,
      value: create(ErrorDetailSchema, { reason, eventItemId: 'i1', remaining }),
    },
  ]);
}

describe('registration errors', () => {
  it('says how many seats are left on a quantity error', () => {
    expect(registrationErrorMessage(withDetail('QUANTITY_EXCEEDED', 2))).toBe(
      '數量不足，還剩 2 個',
    );
  });

  it('explains BELOW_ATTENDED', () => {
    expect(registrationErrorMessage(withDetail('BELOW_ATTENDED'))).toBe(
      '已經有人到場，這個項目不能減到比已到的少，也不能取消報名',
    );
  });

  it('shows the server message for the other reasons', () => {
    for (const reason of [
      'NOT_MODIFIABLE',
      'HAS_CONFIRMED_PAYMENT',
      'CONFLICT',
      'NOTICE_REQUIRED',
    ]) {
      expect(registrationErrorMessage(withDetail(reason))).toBe('server words');
    }
    expect(registrationErrorMessage(new Error('boom'))).toBe('發生錯誤，請稍後再試');
  });

  it('names the item the error is about', () => {
    expect(registrationErrorItemId(withDetail('QUANTITY_EXCEEDED'))).toBe('i1');
    expect(registrationErrorItemId(new ConnectError('x', Code.Internal))).toBeUndefined();
    expect(registrationErrorItemId(new Error('x'))).toBeUndefined();
  });
});
