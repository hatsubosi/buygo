import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  EventDiscountSchema,
  EventItemSchema,
  EventSchema,
  EventSettingsSchema,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import {
  discountGroup,
  eventFieldError,
  eventForm,
  fillEventForm,
  itemGroup,
  nextLevel,
  toEventInput,
} from './event-settings-form';

const at = (iso: string) => timestampFromDate(new Date(iso));

function stored() {
  const ev = create(EventSchema, {
    id: 'e1',
    settings: create(EventSettingsSchema, {
      title: '12/20 桌遊聚會',
      description: '包場一個下午',
      location: '骰子工坊',
      noticeText: '活動前五天起不退費',
      startTime: at('2026-12-20T05:00:00Z'),
      endTime: at('2026-12-20T10:00:00Z'),
      registrationDeadline: at('2026-12-18T15:59:00Z'),
      allowModification: false,
      payment: { cashEnabled: true, transferEnabled: true, transferInstructions: '國泰世華' },
    }),
  });
  const items = [
    create(EventItemSchema, {
      id: 'i1',
      name: '入場',
      price: 300n,
      allowMultiple: true,
      maxParticipants: 24,
      minParticipants: 10,
      registeredQuantity: 18,
    }),
    create(EventItemSchema, {
      id: 'i2',
      name: '午餐便當',
      price: 150n,
      startTime: at('2026-12-20T04:00:00Z'),
      endTime: at('2026-12-20T05:00:00Z'),
    }),
  ];
  const discounts = [create(EventDiscountSchema, { minDistinctItems: 2, discountAmount: 50n })];
  return { ev, items, discounts };
}

describe('event settings form', () => {
  it('sends back what it was filled with, items by ID, in Taipei time', () => {
    const { ev, items, discounts } = stored();
    const form = eventForm();
    fillEventForm(form, ev, items, discounts);
    expect(form.controls.startTime.value).toBe('2026-12-20T13:00');
    expect(form.controls.deadline.value).toBe('2026-12-18T23:59');
    expect(form.controls.items.at(1).controls.start.value).toBe('2026-12-20T12:00');
    expect(form.valid).toBe(true);

    const out = toEventInput(form);
    expect(out.settings.title).toBe('12/20 桌遊聚會');
    expect(out.settings.allowModification).toBe(false);
    expect(out.settings.registrationDeadline).toEqual(at('2026-12-18T15:59:00Z'));
    expect(out.settings.payment?.transferEnabled).toBe(true);
    expect(
      out.items.map((i) => [i.id, i.name, i.price, i.maxParticipants, i.minParticipants]),
    ).toEqual([
      ['i1', '入場', 300n, 24, 10],
      ['i2', '午餐便當', 150n, undefined, undefined],
    ]);
    expect(out.items[1].startTime).toEqual(at('2026-12-20T04:00:00Z'));
    expect(out.items[0].startTime).toBeUndefined();
    expect(out.discounts.map((d) => [d.minDistinctItems, d.discountAmount])).toEqual([[2, 50n]]);
  });

  it('keeps every stored instant to the second when no time was typed', () => {
    const { ev, items } = stored();
    const settings = ev.settings!;
    settings.startTime = at('2026-12-20T05:00:07Z');
    settings.endTime = at('2026-12-20T10:00:08Z');
    settings.registrationDeadline = at('2026-12-18T15:59:09Z');
    items[1].startTime = at('2026-12-20T04:00:10Z');
    items[1].endTime = at('2026-12-20T05:00:11Z');
    const form = eventForm();
    fillEventForm(form, ev, items, []);

    const out = toEventInput(form, { settings, items });
    expect(out.settings.startTime).toEqual(settings.startTime);
    expect(out.settings.endTime).toEqual(settings.endTime);
    expect(out.settings.registrationDeadline).toEqual(settings.registrationDeadline);
    expect(out.items[1].startTime).toEqual(items[1].startTime);
    expect(out.items[1].endTime).toEqual(items[1].endTime);
  });

  it('starts a new event with one empty item, cash only and changes allowed', () => {
    const form = eventForm();
    fillEventForm(form);
    expect(form.controls.items.length).toBe(1);
    expect(form.controls.items.at(0).controls.id.value).toBe('');
    expect(form.controls.discounts.length).toBe(0);
    expect(form.controls.cash.value).toBe(true);
    expect(form.controls.transfer.value).toBe(false);
    expect(form.controls.allowModification.value).toBe(true);
    // Name, price and the event's times are required.
    expect(form.valid).toBe(false);
  });

  it('takes whole numbers only: a price from 0, a minimum from 1', () => {
    const g = itemGroup();
    g.patchValue({ name: '入場', price: '0', min: '1', max: '0' });
    expect(g.valid).toBe(true);
    for (const [field, value] of [
      ['price', '-1'],
      ['price', '12.5'],
      ['price', '1000000001'],
      ['min', '0'],
      ['max', '-3'],
    ] as const) {
      const row = itemGroup();
      row.patchValue({ name: '入場', price: '0', [field]: value });
      expect(row.controls[field].invalid, `${field}=${value}`).toBe(true);
    }
    const min = itemGroup();
    min.controls.min.setValue('0');
    expect(eventFieldError(min.controls.min, '下限')).toBe('請填 1 以上的整數');
    min.controls.price.setValue('-1');
    expect(eventFieldError(min.controls.price, '價格')).toBe('請填 0 以上的整數');
  });

  it('reads typed numbers like every amount field: 1,000 is 1000, full-width too', () => {
    const { ev, items } = stored();
    const form = eventForm();
    fillEventForm(form, ev, items, []);
    const row = form.controls.items.at(0);
    row.patchValue({ price: '1,000', max: '１，０００', min: '１０' });
    const discount = discountGroup();
    discount.patchValue({ minItems: '２', amount: '1,500' });
    form.controls.discounts.push(discount);
    expect(form.controls.items.at(0).valid).toBe(true);
    expect(form.controls.discounts.valid).toBe(true);
    const out = toEventInput(form);
    expect(out.items[0].price).toBe(1000n);
    expect(out.items[0].maxParticipants).toBe(1000);
    expect(out.items[0].minParticipants).toBe(10);
    expect(out.discounts.map((d) => [d.minDistinctItems, d.discountAmount])).toEqual([[2, 1500n]]);
    // A misplaced comma is refused, not dropped.
    for (const price of ['1,,000', ',5', '5,']) {
      row.controls.price.setValue(price);
      expect(row.controls.price.invalid, price).toBe(true);
    }
  });

  it('keeps a cap at or above the seats taken (EV-03)', () => {
    const { items } = stored();
    const g = itemGroup(items[0]);
    g.patchValue({ name: '入場', price: '300', max: '17' });
    expect(g.errors).toEqual({ capBelowRegistered: 18 });
    g.controls.max.setValue('18');
    expect(g.errors).toBeNull();
    g.controls.max.setValue('');
    expect(g.errors).toBeNull();
  });

  it('refuses an end before the start, for the event and for an item', () => {
    const form = eventForm();
    form.patchValue({ startTime: '2026-12-20T13:00', endTime: '2026-12-20T12:59' });
    expect(form.errors).toEqual({ endBeforeStart: true });
    const g = itemGroup();
    g.patchValue({ start: '2026-12-20T13:00', end: '2026-12-20T12:00' });
    expect(g.errors).toEqual({ endBeforeStart: true });
    g.controls.end.setValue('2026-12-20T13:00');
    expect(g.errors).toBeNull();
  });

  it('gives each discount level its own item count, from 2 up', () => {
    const form = eventForm();
    expect(nextLevel(form)).toBe(2);
    form.controls.discounts.push(discountGroup());
    form.controls.discounts.at(0).controls.amount.setValue('50');
    expect(nextLevel(form)).toBe(3);
    const second = discountGroup();
    second.patchValue({ minItems: '2', amount: '80' });
    form.controls.discounts.push(second);
    expect(form.controls.discounts.errors).toEqual({ sameLevel: true });
    second.controls.minItems.setValue('1');
    expect(second.controls.minItems.invalid).toBe(true);
    expect(eventFieldError(second.controls.minItems, '項目數')).toBe('請填 2 以上的整數');
    second.controls.minItems.setValue('3');
    expect(form.controls.discounts.valid).toBe(true);
    second.controls.amount.setValue('0');
    expect(second.controls.amount.invalid).toBe(true);
  });
});
