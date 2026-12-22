import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  GroupBuySettingsSchema,
  PaymentTiming,
  PickupInfoMode,
  PickupTiming,
  PickupType,
  PricingMode,
  RoundingMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { overrideDeviceTimeZone } from '../../../../shared/utils/local-time';
import { fieldError, settingsForm, settingsValue, toSettings } from './settings-form';

const STORED = create(GroupBuySettingsSchema, {
  title: '2026 冬季東京藥妝零食代購',
  description: '12 月初飛東京',
  coverImageKey: 'cover/u1/abc.jpg',
  deadline: timestampFromDate(new Date('2026-11-30T15:59:00Z')),
  sourceCurrency: 'JPY',
  exchangeRate: '0.215',
  actualExchangeRate: '0.209',
  rounding: { method: RoundingMethod.ROUND, digit: 1 },
  pricingMode: PricingMode.WHOLE_ORDER,
  noticeText: '先付款才會下單',
  expectedArrivalText: '12 月下旬',
  pickupTiming: PickupTiming.AT_ARRIVAL,
  paymentTiming: PaymentTiming.AT_DELIVERY,
  payment: { cashEnabled: false, transferEnabled: true, transferInstructions: '玉山 808' },
  pickupOptions: [
    { type: PickupType.SELF, fee: 0n, infoMode: PickupInfoMode.COLLECT, note: '面交（限雙北）' },
    {
      type: PickupType.STORE,
      fee: 60n,
      infoMode: PickupInfoMode.EXTERNAL_LINK,
      externalUrl: 'https://emap.pcsc.com.tw/',
    },
  ],
});

describe('settings form in other zones', () => {
  it('reads the deadline in the device zone and keeps the stored time while the text is the same', () => {
    overrideDeviceTimeZone('America/New_York');
    const stored = timestampFromDate(new Date('2026-11-01T06:30:20Z')); // the second 01:30
    const base = create(GroupBuySettingsSchema, { ...STORED, deadline: stored });
    const v = settingsValue(base);
    expect(v.deadline).toBe('2026-11-01T01:30');
    expect(toSettings(v, base).deadline).toEqual(stored);
    // Typed again: read afresh, as the earlier one.
    expect(toSettings({ ...v, deadline: '2026-11-01T01:45' }, base).deadline).toEqual(
      timestampFromDate(new Date('2026-11-01T05:45:00Z')),
    );
  });

  it('refuses a deadline in the hour the clocks skip', () => {
    overrideDeviceTimeZone('America/New_York');
    const c = settingsForm().controls;
    c.deadline.setValue('2026-03-08T02:30');
    expect(fieldError(c.deadline, '截止時間')).toBe('請填完整的日期與時間');
    c.deadline.setValue('2026-03-08T03:30');
    expect(fieldError(c.deadline, '截止時間')).toBe('');
  });
});

describe('settings form', () => {
  it('fills the form from stored settings, in Taipei time', () => {
    const v = settingsValue(STORED);
    expect(v.deadline).toBe('2026-11-30T23:59');
    expect(v.self).toEqual({ enabled: true, fee: 0, note: '面交（限雙北）' });
    expect(v.store).toEqual({ enabled: true, fee: 60, note: '' });
    expect(v.home.enabled).toBe(false);
    expect(v.storeInfoMode).toBe(PickupInfoMode.EXTERNAL_LINK);
    expect(v.storeExternalUrl).toBe('https://emap.pcsc.com.tw/');
    expect(v.cash).toBe(false);
    expect(v.transfer).toBe(true);
    expect(v.roundingMethod).toBe(RoundingMethod.ROUND);
    expect(v.roundingDigit).toBe(1);
  });

  it('sends the rate as parsed text: ASCII digits, no commas', () => {
    const v = settingsValue(STORED);
    expect(toSettings({ ...v, exchangeRate: ' １２３４．５ ' }, STORED).exchangeRate).toBe(
      '1234.5',
    );
    expect(toSettings({ ...v, exchangeRate: '0.21' }, STORED).exchangeRate).toBe('0.21');
  });

  it('sends back every setting, keeping what the page does not edit', () => {
    const s = toSettings(settingsValue(STORED), STORED);
    expect(s.pricingMode).toBe(PricingMode.WHOLE_ORDER);
    expect(s.actualExchangeRate).toBe('0.209');
    expect(s.deadline).toEqual(STORED.deadline);
    expect(s.pickupOptions.map((o) => [o.type, o.fee, o.note, o.infoMode, o.externalUrl])).toEqual([
      [PickupType.SELF, 0n, '面交（限雙北）', PickupInfoMode.COLLECT, ''],
      [PickupType.STORE, 60n, '', PickupInfoMode.EXTERNAL_LINK, 'https://emap.pcsc.com.tw/'],
    ]);
    expect(s.payment).toMatchObject({ cashEnabled: false, transferEnabled: true });
    expect(s.title).toBe(STORED.title);
  });

  it('trims the title, notes and link; an empty deadline means none', () => {
    const v = settingsValue(STORED);
    const s = toSettings({
      ...v,
      title: '  冬季代購 ',
      deadline: '',
      self: { ...v.self, note: '  面交  ' },
      storeExternalUrl: ' https://x.example/a ',
    });
    expect(s.title).toBe('冬季代購');
    expect(s.deadline).toBeUndefined();
    expect(s.pickupOptions[0].note).toBe('面交');
    expect(s.pickupOptions[1].externalUrl).toBe('https://x.example/a');
    // A new group buy leaves the pricing mode to the server's default.
    expect(s.pricingMode).toBe(PricingMode.UNSPECIFIED);
  });

  it('drops the store link when members fill store and recipient here', () => {
    const v = settingsValue(STORED);
    const s = toSettings({ ...v, storeInfoMode: PickupInfoMode.COLLECT });
    expect(s.pickupOptions[1]).toMatchObject({ infoMode: PickupInfoMode.COLLECT, externalUrl: '' });
  });

  it('starts a new group buy with cash on and no pickup option', () => {
    const v = settingsValue();
    expect(v.cash).toBe(true);
    expect(v.sourceCurrency).toBe('JPY');
    expect([v.self.enabled, v.store.enabled, v.home.enabled]).toEqual([false, false, false]);
  });

  it('checks the fields the way the server does', () => {
    const form = settingsForm();
    const c = form.controls;
    expect(fieldError(c.title, '標題')).toBe('請填寫標題');
    c.title.setValue('   ');
    expect(fieldError(c.title, '標題')).toBe('請填寫標題');
    c.title.setValue('x'.repeat(101));
    expect(fieldError(c.title, '標題')).toBe('標題最多 100 字');

    for (const bad of ['0', '0.0', '1.1234567', '1e3', '-1', '1,000', '1234567']) {
      c.exchangeRate.setValue(bad);
      expect(c.exchangeRate.hasError('rate'), bad).toBe(true);
    }
    for (const bad of [
      '+1',
      'abc',
      '１２３４５６７',
      '1,234,567',
      '0,0',
      '0,215',
      '1,5',
      '１，５',
    ]) {
      c.exchangeRate.setValue(bad);
      expect(c.exchangeRate.hasError('rate'), bad).toBe(true);
    }
    for (const good of ['0.215', '1', '123456.123456', '１２３', '０．２１５']) {
      c.exchangeRate.setValue(good);
      expect(c.exchangeRate.valid, good).toBe(true);
    }
    expect((c.exchangeRate.setValue('0'), fieldError(c.exchangeRate, '報價匯率'))).toBe(
      '請填大於 0 的數字，最多 6 位小數',
    );

    c.deadline.setValue('2026-02-30T10:00');
    expect(fieldError(c.deadline, '截止時間')).toBe('請填完整的日期與時間');
    c.storeExternalUrl.setValue('emap.pcsc.com.tw');
    expect(fieldError(c.storeExternalUrl, '連結')).toBe('請填 https:// 開頭的網址');
    c.storeExternalUrl.setValue('http://emap.pcsc.com.tw/x');
    expect(fieldError(c.storeExternalUrl, '連結')).toBe('請填 https:// 開頭的網址');
    c.storeExternalUrl.setValue('https://emap.pcsc.com.tw/x');
    expect(c.storeExternalUrl.valid).toBe(true);
    c.storeExternalUrl.setValue('https://a.example/' + 'x'.repeat(2000));
    expect(fieldError(c.storeExternalUrl, '連結')).toBe('連結最多 2000 字');
    c.storeExternalUrl.setValue('');
    c.self.controls.fee.setValue(-1);
    expect(fieldError(c.self.controls.fee, '運費')).toBe('請填 0 以上的整數');
    c.self.controls.fee.setValue(1.5);
    expect(c.self.controls.fee.invalid).toBe(true);
    c.self.controls.note.setValue('x'.repeat(31));
    expect(fieldError(c.self.controls.note, '備註')).toBe('備註最多 30 字');
  });
});
