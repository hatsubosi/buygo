import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  LifecycleStatus,
  PaymentStatus,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  EventItemSchema,
  EventSchema,
  ListEventRegistrationsResponseSchema,
  RegistrationSchema,
  type Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../core/event/event.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { EventFrameState } from '../event-frame.state';
import { RegistrationsPageComponent, STALE_TEXT } from './registrations-page.component';

const items = [
  create(EventItemSchema, {
    id: 'i1',
    name: '入場',
    maxParticipants: 24,
    minParticipants: 10,
    registeredQuantity: 18,
    allowMultiple: true,
  }),
  create(EventItemSchema, { id: 'i2', name: '午餐便當', registeredQuantity: 11 }),
];

const reg = (id: string, name: string, attended = 0, quantity = 3): Registration =>
  create(RegistrationSchema, {
    id,
    user: { id: `u-${id}`, displayName: name },
    contact: { platform: ContactPlatform.LINE, handle: `${id}_line` },
    items: [{ eventItemId: 'i1', itemName: '入場', quantity, attendedQuantity: attended }],
    discount: 0n,
    summary: { payable: 900n, difference: 900n, status: PaymentStatus.UNPAID },
  });

const res = (regs: Registration[], attended = 7) =>
  create(ListEventRegistrationsResponseSchema, {
    registrations: regs,
    pageInfo: { total: regs.length },
    attendance: [
      {
        eventItemId: 'i1',
        itemName: '入場',
        registrationCount: 11,
        registeredQuantity: 18,
        attendedQuantity: attended,
      },
      {
        eventItemId: 'i2',
        itemName: '午餐便當',
        registrationCount: 7,
        registeredQuantity: 11,
        attendedQuantity: 4,
      },
    ],
    totalCount: 11,
    notFullyPaidCount: 5,
    notFullyAttendedCount: 8,
  });

async function setup(
  o: { status?: LifecycleStatus; regs?: Registration[]; list?: () => Promise<unknown> } = {},
) {
  const regs = o.regs ?? [reg('r1', '阿華', 1), reg('r2', 'Kai')];
  const events = {
    getEvent: vi.fn().mockResolvedValue({ event: create(EventSchema, { id: 'e1' }), items }),
    listRegistrations: o.list ? vi.fn(o.list) : vi.fn().mockResolvedValue(res(regs)),
    setAttendance: vi.fn(),
    adjustRegistration: vi.fn(),
    removeRegistration: vi.fn().mockResolvedValue(undefined),
    addRegistrationPayment: vi.fn(),
  };
  const favorites = { lookupUser: vi.fn() };
  const frame = {
    reopen: vi.fn(),
    event: signal(
      create(EventSchema, { id: 'e1', effectiveStatus: o.status ?? LifecycleStatus.OPEN }),
    ),
    refresh: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: EventService, useValue: events },
      { provide: FavoritesService, useValue: favorites },
      { provide: EventFrameState, useValue: frame },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: {
            pathFromRoot: [{ paramMap: convertToParamMap({ id: 'e1' }) }],
            queryParamMap: convertToParamMap({}),
          },
        },
      },
    ],
  });
  const fixture = TestBed.createComponent(RegistrationsPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { el, events, favorites, frame, settle };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const named = (root: ParentNode, label: string) =>
  root.querySelector(`button[aria-label="${label}"]`) as HTMLButtonElement;
/** The name in a registration's row: pressing it opens 修改報名. */
const nameOf = (el: HTMLElement, id: string) =>
  el.querySelector(
    `[data-registration="${id}"] [data-testid="registration-name"]`,
  ) as HTMLButtonElement;
const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;
const chip = (el: HTMLElement, label: string) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('[aria-label="篩選報名"] button')).find((b) =>
    text(b).startsWith(label),
  ) as HTMLButtonElement;
const totalsOf = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLElement>('[data-testid="item-total"]'));

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('RegistrationsPageComponent', () => {
  it('has 替別人報名 as the only primary button, beside the page heading', async () => {
    const { el } = await setup();
    const primary = Array.from(el.querySelectorAll('.ui-btn--primary'));
    expect(primary.map(text)).toEqual(['替別人報名']);
    const header = primary[0].closest('ui-page-header');
    expect(text(header?.querySelector('h2'))).toBe('報名與出席');
  });

  it('offers 替別人報名 only once the roster is on screen', async () => {
    const byText = (el: HTMLElement) =>
      Array.from(el.querySelectorAll('button')).filter((b) => text(b) === '替別人報名');
    // Still reading: the heading is there, the button is not.
    let finish: (v: unknown) => void = () => undefined;
    const reading = await setup({ list: () => new Promise((r) => (finish = r)) });
    expect(text(reading.el.querySelector('ui-page-header h2'))).toBe('報名與出席');
    expect(byText(reading.el)).toHaveLength(0);
    finish(res([reg('r1', '阿華', 1)]));
    await reading.settle();
    expect(byText(reading.el)).toHaveLength(1);
    TestBed.resetTestingModule();
    // The read failed and there is nothing to show.
    const failed = await setup({
      list: () => Promise.reject(new ConnectError('boom', Code.Unavailable)),
    });
    expect(failed.el.querySelector('ui-load-error')).not.toBeNull();
    expect(byText(failed.el)).toHaveLength(0);
  });

  it('gives each total a short phone line next to the long one', async () => {
    const { el } = await setup();
    const first = totalsOf(el)[0];
    const min = first.querySelector('[data-testid="item-min"]') as HTMLElement;
    expect(text(min.querySelector('[data-testid="short"]'))).toBe('下限 10 已達到');
    expect(text(min.querySelector('[data-testid="long"]'))).toBe('下限 10 名額，已達到');
    expect(text(first)).toContain('上限 24');
  });

  it('heads with every item, then the chips with their counts', async () => {
    const { el } = await setup();
    const totals = totalsOf(el).map(text);
    expect(text(el.querySelector('[data-testid="item-totals"]'))).toMatch(
      /^已到 \/ 已報\s*單位是名額/,
    );
    expect(totals[0]).toMatch(/入場\s*7\s*\/ 18/);
    // No minimum set: no line about it.
    expect(totalsOf(el)[1].querySelector('[data-testid="item-min"]')).toBeNull();
    expect(totals[0]).toContain('下限 10 名額，已達到');
    expect(totals[1]).toContain('不限上限');
    expect(Array.from(el.querySelectorAll('[aria-label="篩選報名"] button')).map(text)).toEqual([
      '全部 11',
      '還沒到齊 8',
      '未付清 5',
      '入場 11',
      '午餐便當 7',
    ]);
  });

  it('filters by item and heads with that item only', async () => {
    const { el, events, settle } = await setup();
    chip(el, '午餐便當').click();
    await settle();
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', {
      eventItemId: 'i2',
      query: '',
      offset: 0,
    });
    expect(totalsOf(el)).toHaveLength(1);
    expect(text(totalsOf(el)[0])).toMatch(/午餐便當\s*4\s*\/ 11/);
  });

  it('marks everyone in, keeps the row under 還沒到齊 and refreshes the head', async () => {
    const { el, events, settle } = await setup();
    chip(el, '還沒到齊').click();
    await settle();
    events.setAttendance.mockResolvedValue(reg('r2', 'Kai', 3));
    events.listRegistrations.mockResolvedValue(res([], 10));
    named(el, 'Kai 全部到齊').click();
    await settle();
    expect(events.setAttendance).toHaveBeenCalledWith('r2', [
      { eventItemId: 'i1', attendedQuantity: 3, expectedAttendedQuantity: 0 },
    ]);
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', {
      notFullyAttendedOnly: true,
      query: '',
      limit: 1,
    });
    expect(text(el.querySelector('[data-registration="r2"]'))).toContain('已到齊');
    expect(text(totalsOf(el)[0])).toMatch(/入場\s*10\s*\/ 18/);
  });

  it('reads the registration again when someone else changed it', async () => {
    const { el, events, settle } = await setup();
    events.setAttendance.mockRejectedValue(new ConnectError('stale', Code.Aborted));
    events.listRegistrations.mockResolvedValue(res([reg('r1', '阿華', 2), reg('r2', 'Kai')]));
    named(el, '阿華 入場 已到加一').click();
    await settle();
    const row = el.querySelector('[data-registration="r1"]');
    expect(text(row?.querySelector('[role="alert"]'))).toBe(STALE_TEXT);
    expect(named(el, '阿華 入場 ×3，已到 2 / 3，點一下加一')).not.toBeNull();
  });

  it('goes back to the old value and says why when the call fails', async () => {
    const { el, events, settle } = await setup();
    events.setAttendance.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    named(el, '阿華 入場 已到加一').click();
    await settle();
    expect(named(el, '阿華 入場 ×3，已到 1 / 3，點一下加一')).not.toBeNull();
    expect(el.querySelector('[data-registration="r1"] [role="alert"]')).not.toBeNull();
  });

  it('refuses 移除報名 once someone arrived, and confirms it otherwise', async () => {
    const { el, events, settle } = await setup();
    const removeIn = () =>
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button')).find(
        (b) => text(b) === '移除報名',
      ) as HTMLButtonElement;
    // 移除報名 is in 修改報名, which the name opens.
    nameOf(el, 'r1').click();
    await settle();
    expect(text(overlay())).toContain('修改報名：阿華');
    expect(removeIn().disabled).toBe(true);
    expect(text(overlay())).toContain('有已到名額，不能移除');
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '取消')
      ?.click();
    await settle();
    expect(events.removeRegistration).not.toHaveBeenCalled();

    nameOf(el, 'r2').click();
    await settle();
    expect(removeIn().disabled).toBe(false);
    removeIn().click();
    await settle();
    expect(text(overlay())).not.toContain('修改報名：Kai');
    expect(text(overlay())).toContain('報名與付款紀錄會一起刪除；收過錢的要先記一筆退款');
    const go = Array.from(overlay().querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => text(b) === '移除報名',
    );
    go?.click();
    await settle();
    expect(events.removeRegistration).toHaveBeenCalledWith('r2');
  });

  it('locks attendance on an archived event', async () => {
    const { el } = await setup({ status: LifecycleStatus.ARCHIVED });
    expect(text(el)).toContain('活動已封存，出席紀錄不能再改');
    expect(named(el, 'Kai 全部到齊').disabled).toBe(true);
    expect(nameOf(el, 'r2').disabled).toBe(true);
    const add = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => text(b) === '替別人報名',
    );
    expect(add?.disabled).toBe(true);
  });

  it('gives each item a column while they are few, and says what each person owes', async () => {
    const { el } = await setup();
    const list = el.querySelector<HTMLElement>('[data-testid="registrations-table"]');
    expect(list?.style.getPropertyValue('--reg-cols')).toBe('minmax(0, 2fr) minmax(0, 1fr)');
    expect(el.querySelectorAll('[data-testid="registration"]')).toHaveLength(2);
    const kai = el.querySelector('[data-registration="r2"]');
    expect(text(kai?.querySelector('[data-testid="registration-money"]'))).toBe(
      '應補 NT$900尚未付款 付款紀錄',
    );
    expect(text(kai)).toContain('LINE · r2_line');
    expect(text(el)).toContain('顯示 2 筆，共 2 筆。點名字可以修改報名或移除報名。');
  });

  it('says 沒有符合的報名 when a filter matches nobody', async () => {
    const { el, events, settle } = await setup();
    events.listRegistrations.mockResolvedValue(res([]));
    chip(el, '未付清').click();
    await settle();
    expect(text(el.querySelector('ui-empty'))).toContain('沒有符合的報名');
  });

  it('registers someone new for them after looking up their ID', async () => {
    const { el, events, favorites, settle } = await setup();
    favorites.lookupUser.mockResolvedValue({ id: 'u9', displayName: '小芸' });
    events.adjustRegistration.mockResolvedValue(reg('r9', '小芸'));
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '替別人報名')
      ?.click();
    await settle();
    const id = overlay().querySelector<HTMLInputElement>('[data-testid="lookup-id"]');
    if (!id) throw new Error('no lookup field');
    id.value = 'U9';
    id.dispatchEvent(new Event('input'));
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '查詢名字')
      ?.click();
    await settle();
    expect(favorites.lookupUser).toHaveBeenCalledWith('u9');
    expect(text(overlay())).toContain('小芸');
    // Contact is required.
    const save = () =>
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '建立報名')
        ?.click();
    overlay().querySelector<HTMLButtonElement>('button[aria-label="增加 入場"]')?.click();
    await settle();
    save();
    await settle();
    expect(events.adjustRegistration).not.toHaveBeenCalled();
    expect(text(overlay())).toContain('請選擇聯絡方式');
    const select = overlay().querySelector('select') as HTMLSelectElement;
    select.value = select.options[1].value;
    select.dispatchEvent(new Event('change'));
    const handle = overlay().querySelector<HTMLInputElement>('input[formcontrolname="handle"]');
    if (!handle) throw new Error('no handle');
    handle.value = 'yun';
    handle.dispatchEvent(new Event('input'));
    await settle();
    save();
    await settle();
    expect(events.adjustRegistration).toHaveBeenCalledTimes(1);
    const [eventId, userId, seats, contact] = events.adjustRegistration.mock.calls[0];
    expect([eventId, userId]).toEqual(['e1', 'u9']);
    expect(
      seats.map((s: { eventItemId: string; quantity: number }) => [s.eventItemId, s.quantity]),
    ).toEqual([['i1', 1]]);
    expect(contact.handle).toBe('yun');
  });

  it('opens 修改報名 for someone already registered', async () => {
    const { el, favorites, settle } = await setup();
    favorites.lookupUser.mockResolvedValue({ id: 'u-r2', displayName: 'Kai' });
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '替別人報名')
      ?.click();
    await settle();
    const id = overlay().querySelector<HTMLInputElement>('[data-testid="lookup-id"]');
    if (!id) throw new Error('no lookup field');
    id.value = 'u-r2';
    id.dispatchEvent(new Event('input'));
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '查詢名字')
      ?.click();
    await settle();
    expect(text(overlay())).toContain('他已經報名了');
    expect(text(overlay())).toContain('修改報名：Kai');
    expect(Array.from(overlay().querySelectorAll('button')).map(text)).toContain('儲存修改');
  });

  it('records a payment for them from 付款紀錄 and goes back to the list', async () => {
    const { el, events, settle } = await setup();
    events.addRegistrationPayment.mockResolvedValue(reg('r2', 'Kai'));
    named(el, '付款紀錄 Kai').click();
    await settle();
    expect(text(overlay())).toContain('付款紀錄：Kai');
    expect(text(overlay())).toContain('還沒有付款紀錄');
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '記一筆收款')
      ?.click();
    await settle();
    const amount = overlay().querySelector<HTMLInputElement>('[data-testid="pay-amount"]');
    expect(amount?.value).toBe('900');
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '記下收款')
      ?.click();
    await settle();
    expect(events.addRegistrationPayment).toHaveBeenCalledWith(
      'r2',
      expect.objectContaining({ amount: 900n }),
    );
    expect(text(overlay())).toContain('付款紀錄：Kai');
  });
});
