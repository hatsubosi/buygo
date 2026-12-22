import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { UserRefSchema } from '../../core/api/gen/buygo/v1/common_pb';
import { OrderSchema } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { pickupQrData, pickupUrl } from './pickup-view';

describe('pickupUrl', () => {
  it('is {site}/pickup/{code}', () => {
    expect(pickupUrl('https://buygo.example', 'abc')).toBe('https://buygo.example/pickup/abc');
    expect(pickupUrl('https://buygo.example//', 'a/b')).toBe('https://buygo.example/pickup/a%2Fb');
  });
});

describe('pickupQrData', () => {
  it('says it is for pickup, with the group buy as the title', () => {
    const order = create(OrderSchema, {
      pickupCode: 'abc',
      groupBuyTitle: '大阪藥妝',
      user: create(UserRefSchema, { displayName: '小明' }),
    });
    expect(pickupQrData('https://buygo.example', order)).toEqual({
      kind: 'pickup',
      dialogTitle: '取貨 QR',
      canvasLabel: '取貨 QR，取貨時給主辦人掃描',
      hint: '取貨時請出示給主辦人掃描。可以先存成圖片，自己沒有網路時出示圖片也可以。',
      filePrefix: '取貨QR',
      url: 'https://buygo.example/pickup/abc',
      subject: '大阪藥妝',
      name: '小明',
      items: '',
    });
  });
});
