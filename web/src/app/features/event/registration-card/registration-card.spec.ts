import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { signal } from '@angular/core';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  RegistrationItemSchema,
  RegistrationSchema,
  type Registration,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { PaymentStatus, PaymentSummarySchema } from '../../../core/api/gen/buygo/v1/common_pb';
import { Viewport } from '../../../core/layout/viewport';
import { FOLD_WAIT_MS, RegistrationCardComponent } from './registration-card';
import {
  allArrived,
  allEntries,
  arrivedLine,
  attendanceCard,
  attendanceStatus,
  cardMoney,
  pressEntry,
  stepEntry,
} from './attendance-view';
import type { AttendanceEntry } from './attendance-view';

const item = (id: string, name: string, quantity: number, attended = 0) =>
  create(RegistrationItemSchema, {
    eventItemId: id,
    itemName: name,
    quantity,
    attendedQuantity: attended,
  });

const reg = (...items: ReturnType<typeof item>[]) =>
  create(RegistrationSchema, { id: 'r1', items });

describe('attendance view', () => {
  it('says 未到／已到 for one seat and 已到 n / m or 已到齊 for several', () => {
    expect(attendanceStatus(0, 1)).toBe('未到');
    expect(attendanceStatus(1, 1)).toBe('已到');
    expect(attendanceStatus(1, 3)).toBe('已到 1 / 3');
    expect(attendanceStatus(3, 3)).toBe('已到齊');
  });

  it('names every button with the person and the item', () => {
    const c = attendanceCard('阿華', item('i1', '入場', 3, 1));
    expect(c.label).toBe('阿華 入場 ×3，已到 1 / 3，點一下加一');
    expect(attendanceCard('阿華', item('i1', '入場', 3, 3)).label).toBe('阿華 入場 ×3，已到齊');
    expect(c.plusLabel).toBe('阿華 入場 已到加一');
    expect(c.minusLabel).toBe('阿華 入場 已到減一');
    expect(c.title).toBe('入場 ×3');
    expect(c.single).toBe(false);
    expect(attendanceCard('Mia', item('i1', '入場', 1, 1)).label).toBe('Mia 入場 ×1，已到');
  });

  it('shows who recorded it and when, only when both are given', () => {
    const it1 = item('i1', '入場', 1, 1);
    expect(attendanceCard('Mia', it1).recorded).toBe('');
    it1.attendedBy = { id: 'u', displayName: '小安', $typeName: 'buygo.v1.UserRef' } as never;
    it1.attendedAt = timestampFromDate(new Date('2026-12-20T05:05:00Z'));
    expect(attendanceCard('Mia', it1).recorded).toBe('小安 · 2026/12/20 13:05 登記');
  });

  it('ticks and unticks one seat, with what was seen as expected', () => {
    expect(pressEntry(item('i1', '入場', 1, 0))).toEqual({
      eventItemId: 'i1',
      attendedQuantity: 1,
      expectedAttendedQuantity: 0,
    });
    expect(pressEntry(item('i1', '入場', 1, 1))?.attendedQuantity).toBe(0);
  });

  it('adds one seat a press when there are several, and stops at all of them', () => {
    expect(pressEntry(item('i1', '入場', 3, 1))).toEqual({
      eventItemId: 'i1',
      attendedQuantity: 2,
      expectedAttendedQuantity: 1,
    });
    expect(pressEntry(item('i1', '入場', 3, 2))?.attendedQuantity).toBe(3);
    expect(pressEntry(item('i1', '入場', 3, 3))).toBeNull();
  });

  it('names what everyone arrived at in one line, with the seats only where there are several', () => {
    expect(arrivedLine(reg(item('i1', '入場', 2, 2), item('i2', '午餐便當', 1, 1)))).toBe(
      '入場 ×2、午餐便當，都到了',
    );
  });

  it('steps within 0 and the seats registered', () => {
    expect(stepEntry(item('i1', '入場', 2, 0), -1)).toBeNull();
    expect(stepEntry(item('i1', '入場', 2, 2), 1)).toBeNull();
    expect(stepEntry(item('i1', '入場', 2, 1), 1)?.attendedQuantity).toBe(2);
  });

  it('sets only the items not yet full for 全部到齊', () => {
    const r = reg(item('i1', '入場', 1, 1), item('i2', '便當', 2, 1));
    expect(allEntries(r)).toEqual([
      { eventItemId: 'i2', attendedQuantity: 2, expectedAttendedQuantity: 1 },
    ]);
    expect(allArrived(r)).toBe(false);
    expect(allArrived(reg(item('i1', '入場', 1, 1)))).toBe(true);
  });
});

const owing = (
  status: PaymentStatus,
  payable: bigint,
  confirmedAmount: bigint,
  discount = 0n,
): Registration =>
  create(RegistrationSchema, {
    id: 'r1',
    discount,
    summary: create(PaymentSummarySchema, {
      status,
      payable,
      confirmedAmount,
      difference: payable - confirmedAmount,
    }),
  });

describe("the card's payment line", () => {
  it('says 應補 alone while nothing is paid: it is the whole 應付', () => {
    expect(cardMoney(owing(PaymentStatus.UNPAID, 710n, 0n, 120n))).toEqual({
      chip: { label: '應補 NT$710', tone: 'warn' },
      note: '尚未付款，多項目優惠 −NT$120',
    });
    expect(cardMoney(owing(PaymentStatus.UNPAID, 150n, 0n)).note).toBe('尚未付款');
  });

  it('writes 應付 and 已付 once money is confirmed', () => {
    expect(cardMoney(owing(PaymentStatus.PARTIAL, 710n, 300n))).toEqual({
      chip: { label: '應補 NT$410', tone: 'warn' },
      note: '部分付款，應付 NT$710，已付 NT$300',
    });
    expect(cardMoney(owing(PaymentStatus.OVERPAID, 710n, 800n))).toEqual({
      chip: { label: '應退 NT$90', tone: 'warn' },
      note: '溢付，應付 NT$710，已付 NT$800',
    });
  });

  it('shows the payment status once nothing is owed either way', () => {
    expect(cardMoney(owing(PaymentStatus.PAID, 400n, 400n, 50n))).toEqual({
      chip: { label: '已付清', tone: 'done' },
      note: '應付 NT$400，多項目優惠 −NT$50',
    });
  });
});

function setup(r: Registration, device: { folds?: boolean; wide?: boolean; calm?: boolean } = {}) {
  TestBed.configureTestingModule({
    providers: [
      {
        provide: Viewport,
        useValue: { wide: signal(device.wide ?? false), calm: signal(device.calm ?? false) },
      },
    ],
  });
  const fixture = TestBed.createComponent(RegistrationCardComponent);
  fixture.componentRef.setInput('registration', r);
  fixture.componentRef.setInput('name', '阿華');
  fixture.componentRef.setInput('folds', device.folds ?? false);
  const asked: AttendanceEntry[][] = [];
  fixture.componentInstance.changed.subscribe((e) => asked.push(e));
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const button = (label: string) =>
    el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`) as HTMLButtonElement;
  return { fixture, el, asked, button };
}

describe('RegistrationCardComponent', () => {
  it('shows the new value at once and keeps it while busy, then drops it', () => {
    const r = reg(item('i1', '入場', 3, 1));
    const { fixture, el, asked, button } = setup(r);
    button('阿華 入場 已到加一').click();
    expect(asked).toEqual([
      [{ eventItemId: 'i1', attendedQuantity: 2, expectedAttendedQuantity: 1 }],
    ]);
    fixture.componentRef.setInput('busy', true);
    fixture.detectChanges();
    expect(el.querySelector('[data-count]')?.getAttribute('data-count')).toBe('2');
    expect(button('阿華 入場 ×3，已到 2 / 3，點一下加一').disabled).toBe(true);
    // The call failed: the page keeps the old registration and stops being busy.
    fixture.componentRef.setInput('busy', false);
    fixture.detectChanges();
    expect(el.querySelector('[data-count]')?.getAttribute('data-count')).toBe('1');
  });

  it('presses a card to fill it, and offers 全部到齊 until everyone is in', () => {
    const { fixture, el, asked, button } = setup(reg(item('i1', '入場', 1), item('i2', '便當', 1)));
    button('阿華 入場 ×1，未到').click();
    expect(asked[0][0].attendedQuantity).toBe(1);
    fixture.componentRef.setInput('busy', true);
    fixture.componentRef.setInput('busy', false);
    fixture.componentRef.setInput(
      'registration',
      reg(item('i1', '入場', 1, 1), item('i2', '便當', 1)),
    );
    fixture.detectChanges();
    expect(button('阿華 入場 ×1，已到').getAttribute('aria-pressed')).toBe('true');
    button('阿華 全部到齊').click();
    expect(asked[1]).toEqual([
      { eventItemId: 'i2', attendedQuantity: 1, expectedAttendedQuantity: 0 },
    ]);
    fixture.componentRef.setInput(
      'registration',
      reg(item('i1', '入場', 1, 1), item('i2', '便當', 1, 1)),
    );
    fixture.detectChanges();
    expect(button('阿華 全部到齊')).toBeNull();
    expect(el.querySelector('[data-testid="all-in"]')?.textContent?.trim()).toBe('已到齊');
  });

  it('adds one seat a press on a row of several, and asks nothing once all are in', () => {
    const { fixture, el, asked, button } = setup(reg(item('i1', '入場', 2), item('i2', '便當', 1)));
    const row = button('阿華 入場 ×2，已到 0 / 2，點一下加一');
    expect(row.hasAttribute('aria-pressed')).toBe(false);
    row.click();
    expect(asked[0]).toEqual([
      { eventItemId: 'i1', attendedQuantity: 1, expectedAttendedQuantity: 0 },
    ]);
    fixture.detectChanges();
    // Only part of them: the box is outlined, the row is not lit.
    expect(el.querySelector('.box--part')?.getAttribute('data-count')).toBe('1');
    expect(el.querySelector('.item.is-lit')).toBeNull();
    fixture.componentRef.setInput('busy', true);
    fixture.componentRef.setInput('busy', false);
    fixture.componentRef.setInput(
      'registration',
      reg(item('i1', '入場', 2, 2), item('i2', '便當', 1)),
    );
    fixture.detectChanges();
    const full = button('阿華 入場 ×2，已到齊');
    expect(full.disabled).toBe(false);
    expect(el.querySelector('.item.is-lit [data-count]')?.getAttribute('data-count')).toBe('2');
    full.click();
    full.click();
    fixture.detectChanges();
    expect(asked).toHaveLength(1);
    expect(el.querySelector('.item.is-lit [data-count]')?.getAttribute('data-count')).toBe('2');
    // − still takes one off.
    button('阿華 入場 已到減一').click();
    expect(asked[1]).toEqual([
      { eventItemId: 'i1', attendedQuantity: 1, expectedAttendedQuantity: 2 },
    ]);
  });

  it('asks nothing while disabled', () => {
    const { fixture, asked, button } = setup(reg(item('i1', '入場', 2)));
    fixture.componentRef.setInput('disabled', true);
    fixture.detectChanges();
    expect(button('阿華 入場 ×2，已到 0 / 2，點一下加一').disabled).toBe(true);
    expect(button('阿華 入場 已到加一').disabled).toBe(true);
    expect(asked).toEqual([]);
  });

  it('opens the registration from the name, unless nothing can change', () => {
    const { fixture, el } = setup(reg(item('i1', '入場', 1)));
    fixture.componentRef.setInput('contact', 'LINE · hua_tw');
    let opened = 0;
    fixture.componentInstance.opened.subscribe(() => opened++);
    fixture.detectChanges();
    const who = el.querySelector<HTMLButtonElement>('[data-testid="registration-name"]');
    expect(who?.textContent?.replace(/\s+/g, ' ').trim()).toBe('阿華LINE · hua_tw，修改報名');
    who?.click();
    expect(opened).toBe(1);
    fixture.componentRef.setInput('disabled', true);
    fixture.detectChanges();
    expect(who?.disabled).toBe(true);
  });

  it('leaves only the attendance when the page says who it is and shows the money', () => {
    const { fixture, el, button } = setup(reg(item('i1', '入場', 1)));
    fixture.componentRef.setInput('bare', true);
    fixture.detectChanges();
    expect(el.querySelector('[data-testid="registration-name"]')).toBeNull();
    expect(el.querySelector('[data-testid="registration-money"]')).toBeNull();
    expect(button('阿華 全部到齊')).not.toBeNull();
  });

  it('makes 全部到齊 a primary button only where the page says it is the main thing', () => {
    const { fixture, button } = setup(reg(item('i1', '入場', 1)));
    expect(button('阿華 全部到齊').classList.contains('ui-btn--secondary')).toBe(true);
    fixture.componentRef.setInput('main', true);
    fixture.detectChanges();
    expect(button('阿華 全部到齊').classList.contains('ui-btn--primary')).toBe(true);
    expect(button('阿華 全部到齊').classList.contains('ui-btn--secondary')).toBe(false);
  });

  it('puts each item in the column of its id when the list lines them up', () => {
    const { fixture, el } = setup(reg(item('i1', '入場', 1), item('i3', '骰子', 1)));
    const columns = () =>
      [...el.querySelectorAll<HTMLElement>('[data-testid="attendance-card"]')].map(
        (li) => li.style.gridColumn,
      );
    expect(columns()).toEqual(['', '']);
    fixture.componentRef.setInput('wide', true);
    fixture.componentRef.setInput('columns', ['i1', 'i2', 'i3']);
    fixture.detectChanges();
    expect(columns()).toEqual(['1', '3']);
  });

  it('shows what is owed and the failure of the last change', () => {
    const { fixture, el } = setup(owing(PaymentStatus.UNPAID, 710n, 0n, 120n));
    expect(el.querySelector('[data-testid="registration-money"]')?.textContent).toContain(
      '應補 NT$710',
    );
    expect(el.querySelector('[role="alert"]')).toBeNull();
    fixture.componentRef.setInput('error', '剛剛有別人改過');
    fixture.detectChanges();
    expect(el.querySelector('[role="alert"]')?.textContent).toBe('剛剛有別人改過');
  });

  describe('once everyone is in', () => {
    afterEach(() => vi.useRealTimers());

    const items = (el: HTMLElement) => el.querySelector('.items') as HTMLElement;
    const line = (el: HTMLElement) =>
      el.querySelector('[data-testid="arrived-line"]') as HTMLElement | null;
    const stamp = (el: HTMLElement) => el.querySelector('[data-testid="all-in"]') as HTMLElement;
    /** The page answers: the registration with everyone in, and no longer busy. */
    const answer = (fixture: ReturnType<typeof setup>['fixture'], r: Registration) => {
      fixture.componentRef.setInput('busy', true);
      fixture.componentRef.setInput('busy', false);
      fixture.componentRef.setInput('registration', r);
      fixture.detectChanges();
    };

    it('arrives folded into one line, with a stamp that does not move, and opens on 展開', async () => {
      const { fixture, el, button } = setup(
        reg(item('i1', '入場', 2, 2), item('i2', '便當', 1, 1)),
        {
          folds: true,
        },
      );
      expect(items(el).hidden).toBe(true);
      expect(line(el)?.hidden).toBe(false);
      expect(line(el)?.querySelector('span')?.textContent).toBe('入場 ×2、便當，都到了');
      expect(stamp(el).classList.contains('is-fresh')).toBe(false);
      document.body.appendChild(el);
      button('展開 阿華').click();
      fixture.detectChanges();
      await fixture.whenStable();
      expect(items(el).hidden).toBe(false);
      expect(line(el)?.hidden).toBe(true);
      expect(document.activeElement).toBe(button('阿華 入場 ×2，已到齊'));
      el.remove();
    });

    it('stamps when the last one comes in here, and folds once the stamp was seen', async () => {
      vi.useFakeTimers();
      const { fixture, el, asked, button } = setup(reg(item('i1', '入場', 2, 1)), { folds: true });
      document.body.appendChild(el);
      const row = button('阿華 入場 ×2，已到 1 / 2，點一下加一');
      row.focus();
      row.click();
      fixture.detectChanges();
      expect(stamp(el).classList.contains('is-fresh')).toBe(true);
      answer(fixture, reg(item('i1', '入場', 2, 2)));
      vi.advanceTimersByTime(FOLD_WAIT_MS - 1);
      fixture.detectChanges();
      expect(items(el).hidden).toBe(false);
      vi.advanceTimersByTime(1);
      fixture.detectChanges();
      await vi.runAllTimersAsync();
      expect(items(el).hidden).toBe(true);
      expect(line(el)?.hidden).toBe(false);
      // The row that was pressed is hidden now: the keyboard is on 展開.
      expect(document.activeElement).toBe(button('展開 阿華'));
      // Taking one off opens it again, and the next stamp is a new one.
      button('阿華 入場 已到減一').click();
      fixture.detectChanges();
      expect(asked[1]).toEqual([
        { eventItemId: 'i1', attendedQuantity: 1, expectedAttendedQuantity: 2 },
      ]);
      expect(items(el).hidden).toBe(false);
      expect(line(el)?.hidden).toBe(true);
      expect(button('阿華 全部到齊')).not.toBeNull();
      el.remove();
    });

    it('does not fold when the last one is taken off again before the stamp was seen', () => {
      vi.useFakeTimers();
      const { fixture, el, button } = setup(reg(item('i1', '入場', 1)), { folds: true });
      button('阿華 入場 ×1，未到').click();
      fixture.detectChanges();
      // The call failed: the page keeps the old registration.
      answer(fixture, reg(item('i1', '入場', 1)));
      vi.advanceTimersByTime(FOLD_WAIT_MS * 2);
      fixture.detectChanges();
      expect(items(el).hidden).toBe(false);
      expect(line(el)?.hidden).toBe(true);
    });

    it('does not wait when the device asks for less motion', () => {
      const { fixture, el, button } = setup(reg(item('i1', '入場', 1)), {
        folds: true,
        calm: true,
      });
      button('阿華 入場 ×1，未到').click();
      fixture.detectChanges();
      expect(items(el).hidden).toBe(true);
      expect(line(el)?.hidden).toBe(false);
    });

    it('stays open from 900px, and anywhere it was not asked to fold', () => {
      const all = reg(item('i1', '入場', 1, 1));
      const wide = setup(all, { folds: true, wide: true });
      expect(items(wide.el).hidden).toBe(false);
      expect(line(wide.el)?.hidden).toBe(true);
      TestBed.resetTestingModule();
      const alone = setup(all);
      expect(items(alone.el).hidden).toBe(false);
      expect(line(alone.el)).toBeNull();
    });
  });
});
