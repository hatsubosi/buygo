import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  RegistrationItemSchema,
  RegistrationSchema,
  type Registration,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { AttendanceItemsComponent } from './attendance-items';
import {
  allArrived,
  allEntries,
  attendanceCard,
  attendanceStatus,
  stepEntry,
  toggleEntry,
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
    expect(c.label).toBe('阿華 入場 ×3，已到 1 / 3');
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

  it('toggles to full and back to 0, with what was seen as expected', () => {
    expect(toggleEntry(item('i1', '入場', 3, 1))).toEqual({
      eventItemId: 'i1',
      attendedQuantity: 3,
      expectedAttendedQuantity: 1,
    });
    expect(toggleEntry(item('i1', '入場', 3, 3)).attendedQuantity).toBe(0);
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

function setup(r: Registration) {
  const fixture = TestBed.createComponent(AttendanceItemsComponent);
  fixture.componentRef.setInput('registration', r);
  fixture.componentRef.setInput('name', '阿華');
  const asked: AttendanceEntry[][] = [];
  fixture.componentInstance.changed.subscribe((e) => asked.push(e));
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const button = (label: string) =>
    el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`) as HTMLButtonElement;
  return { fixture, el, asked, button };
}

describe('AttendanceItemsComponent', () => {
  it('shows the new value at once and keeps it while busy, then drops it', () => {
    const r = reg(item('i1', '入場', 3, 1));
    const { fixture, el, asked, button } = setup(r);
    button('阿華 入場 已到加一').click();
    expect(asked).toEqual([
      [{ eventItemId: 'i1', attendedQuantity: 2, expectedAttendedQuantity: 1 }],
    ]);
    fixture.componentRef.setInput('busy', true);
    fixture.detectChanges();
    expect(el.querySelector('.box')?.getAttribute('data-count')).toBe('2');
    expect(button('阿華 入場 ×3，已到 2 / 3').disabled).toBe(true);
    // The call failed: the page keeps the old registration and stops being busy.
    fixture.componentRef.setInput('busy', false);
    fixture.detectChanges();
    expect(el.querySelector('.box')?.getAttribute('data-count')).toBe('1');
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
    expect(el.querySelector('ui-tag')?.textContent?.trim()).toBe('已到齊');
  });

  it('asks nothing while disabled', () => {
    const { fixture, asked, button } = setup(reg(item('i1', '入場', 2)));
    fixture.componentRef.setInput('disabled', true);
    fixture.detectChanges();
    expect(button('阿華 入場 ×2，已到 0 / 2').disabled).toBe(true);
    expect(button('阿華 入場 已到加一').disabled).toBe(true);
    expect(asked).toEqual([]);
  });
});
