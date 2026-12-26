import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  LifecycleStatus,
  PaymentMethod,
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
import { Busy } from '../../../../core/layout/busy';
import { Camera } from '../../../../core/scan/camera';
import { QrReader } from '../../../../core/scan/qr-reader';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { EventFrameState } from '../event-frame.state';
import {
  RegistrationsPageComponent,
  SEARCH_DELAY_MS,
  STALE_TEXT,
  UNSURE_ADD_TEXT,
} from './registrations-page.component';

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

const reg = (
  id: string,
  name: string,
  attended = 0,
  quantity = 3,
  difference = 900n,
): Registration =>
  create(RegistrationSchema, {
    id,
    eventId: 'e1',
    user: { id: `u-${id}`, displayName: name },
    contact: { platform: ContactPlatform.LINE, handle: `${id}_line` },
    items: [{ eventItemId: 'i1', itemName: '入場', quantity, attendedQuantity: attended }],
    discount: 0n,
    summary: {
      payable: 900n,
      difference,
      status: difference > 0n ? PaymentStatus.UNPAID : PaymentStatus.PAID,
    },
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
  o: {
    status?: LifecycleStatus;
    regs?: Registration[];
    list?: () => Promise<unknown>;
    camera?: 'refused';
  } = {},
) {
  const regs = o.regs ?? [reg('r1', '阿華', 1), reg('r2', 'Kai')];
  const events = {
    getEvent: vi.fn().mockResolvedValue({ event: create(EventSchema, { id: 'e1' }), items }),
    listRegistrations: o.list ? vi.fn(o.list) : vi.fn().mockResolvedValue(res(regs)),
    setAttendance: vi.fn(),
    adjustRegistration: vi.fn(),
    addWalkInRegistration: vi.fn(),
    updateWalkInRegistration: vi.fn(),
    removeRegistration: vi.fn().mockResolvedValue(undefined),
    addRegistrationPayment: vi.fn(),
    registrationByCheckinCode: vi.fn().mockResolvedValue(regs[0]),
  };
  // The scan panel's camera: every look at it reads the same 報到 QR. jsdom has no media playback.
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
  const stream = { getTracks: () => [] } as unknown as MediaStream;
  const camera = {
    open:
      o.camera === 'refused'
        ? vi.fn().mockRejectedValue(new Error('NotAllowedError'))
        : vi.fn().mockResolvedValue(stream),
    close: vi.fn(),
  };
  const reader = {
    load: vi.fn().mockResolvedValue(() => Promise.resolve('https://buygo.example/checkin/code-1')),
  };
  const favorites = { lookupUser: vi.fn() };
  const frame = {
    reopen: vi.fn(),
    event: signal(
      create(EventSchema, {
        id: 'e1',
        effectiveStatus: o.status ?? LifecycleStatus.OPEN,
        // Members may pay either way; a transfer is what their own form starts on.
        settings: { payment: { transferEnabled: true, cashEnabled: true } },
      }),
    ),
    refresh: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: EventService, useValue: events },
      { provide: Camera, useValue: camera },
      { provide: QrReader, useValue: reader },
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
  /** Waits for something the scan panel shows after its next look at the camera. */
  const shown = async <T>(find: () => T | null | undefined): Promise<T> => {
    for (let i = 0; i < 60; i++) {
      const found = find();
      if (found) return found;
      await new Promise((r) => setTimeout(r, 25));
      await settle();
    }
    throw new Error('the scan panel never showed it');
  };
  /** Presses 掃報到碼 and waits for whoever the camera sees. */
  const scan = async (): Promise<HTMLElement> => {
    scanButtons(el)[0].click();
    return shown(() => el.querySelector<HTMLElement>('[data-testid="scanned"]'));
  };
  return { fixture, el, events, favorites, frame, camera, settle, shown, scan };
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
/** The 方式 the payment dialog is on. */
const payMethod = () =>
  text(
    overlay().querySelector<HTMLSelectElement>('[data-testid="pay-method"]')?.selectedOptions[0],
  );
const chip = (el: HTMLElement, label: string) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('[aria-label="篩選報名"] button')).find((b) =>
    text(b).startsWith(label),
  ) as HTMLButtonElement;
const scanButtons = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('[data-testid="scan-open"]'));
const totalsOf = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLElement>('[data-testid="item-total"]'));

afterEach(() => {
  vi.restoreAllMocks();
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('RegistrationsPageComponent', () => {
  it('has 掃報到碼 as the primary button, beside the heading and at the bottom of a phone', async () => {
    const { el } = await setup();
    const primary = Array.from(el.querySelectorAll('.ui-btn--primary'));
    expect(primary.map(text)).toEqual(['掃報到碼', '掃報到碼']);
    expect(primary).toEqual(scanButtons(el));
    const header = primary[0].closest('ui-page-header');
    expect(text(header?.querySelector('h2'))).toBe('報名與出席');
    expect(primary[1].closest('[uiBottomBar]')).not.toBeNull();
    const add = Array.from(header?.querySelectorAll('button') ?? []).find(
      (b) => text(b) === '替別人報名',
    );
    expect(add?.classList.contains('ui-btn--secondary')).toBe(true);
    expect(el.querySelector('app-scan-panel')).toBeNull();
  });

  it('says under the two buttons how 替別人報名 and 現場報名 differ', async () => {
    const { el } = await setup();
    const hint = el.querySelector('[data-testid="ways"]');
    expect(text(hint)).toBe(
      '替別人報名：對方有帳號，填他的使用者 ID；已經報過名的，改他那一筆。現場報名：對方沒有帳號，只記名字、項目與備註。',
    );
    expect(hint?.previousElementSibling?.matches('ui-page-header')).toBe(true);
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

  it('keeps the rows on screen while another chip is read, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, events, fixture } = await setup();
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: ReturnType<typeof res>) => void;
    events.listRegistrations.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    chip(el, '午餐便當').click();
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('[data-registration="r1"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="registrations-table"]')?.classList).toContain(
      'ui-reread',
    );
    answer(res([reg('r1', '阿華', 1)]));
    await fixture.whenStable();
    reread.mockRestore();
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
    // The title carries the name: no second line repeats it.
    expect(overlay().querySelector('.who')).toBeNull();
    expect(text(overlay()).split('阿華')).toHaveLength(2);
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
    expect(scanButtons(el).map((b) => b.disabled)).toEqual([true, true]);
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

  // PY-14: an archived event still takes a payment recorded by its managers.
  it('still offers 記一筆收款 in 付款紀錄 on an archived event', async () => {
    const { el, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
    named(el, '付款紀錄 Kai').click();
    await settle();
    const record = Array.from(overlay().querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => text(b) === '記一筆收款',
    );
    expect(record?.disabled).toBe(false);
    record?.click();
    await settle();
    expect(overlay().querySelector('[data-testid="pay-amount"]')).not.toBeNull();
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
    expect(payMethod()).toBe('現金');
    Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '記下收款')
      ?.click();
    await settle();
    expect(events.addRegistrationPayment).toHaveBeenCalledWith(
      'r2',
      expect.objectContaining({ amount: 900n, method: PaymentMethod.CASH }),
    );
    expect(text(overlay())).toContain('付款紀錄：Kai');
  });

  describe('掃報到碼', () => {
    it('shows whoever was scanned, with what they owe, and no one before the first code', async () => {
      const { el, events, camera, scan } = await setup();
      expect(events.registrationByCheckinCode).not.toHaveBeenCalled();
      const scanned = await scan();
      expect(camera.open).toHaveBeenCalledTimes(1);
      expect(events.registrationByCheckinCode).toHaveBeenCalledWith('code-1');
      expect(scanned.getAttribute('data-registration')).toBe('r1');
      expect(text(scanned.querySelector('.scanned__name b'))).toBe('阿華');
      expect(text(scanned.querySelector('.scanned__name span'))).toBe('LINE · r1_line');
      expect(text(scanned.querySelector('ui-tag'))).toBe('應補 NT$900');
      expect(text(scanned.querySelector('.scanned__note'))).toBe('尚未付款');
      expect(text(el.querySelector('[data-testid="scan-tip"]'))).toBe('掃到了：阿華');
      // Its items are not folded away, and 全部到齊 is the main button there.
      expect(scanned.querySelector('[data-testid="arrived-line"]')).toBeNull();
      expect(named(scanned, '阿華 全部到齊').classList.contains('ui-btn--primary')).toBe(true);
    });

    it('records attendance in the panel and in the list with the same call', async () => {
      const { el, events, scan, settle } = await setup();
      const scanned = await scan();
      events.setAttendance.mockResolvedValue(reg('r1', '阿華', 3));
      named(scanned, '阿華 全部到齊').click();
      await settle();
      expect(events.setAttendance).toHaveBeenCalledTimes(1);
      expect(events.setAttendance).toHaveBeenCalledWith('r1', [
        { eventItemId: 'i1', attendedQuantity: 3, expectedAttendedQuantity: 1 },
      ]);
      expect(text(scanned.querySelector('[data-testid="all-in"]'))).toBe('已到齊');
      expect(text(el.querySelector('.list [data-registration="r1"]'))).toContain('已到齊');
    });

    it('writes nothing by scanning, however long the code stays in view', async () => {
      const { events, scan } = await setup();
      await scan();
      await new Promise((r) => setTimeout(r, 450));
      expect(events.registrationByCheckinCode).toHaveBeenCalledTimes(1);
      expect(events.setAttendance).not.toHaveBeenCalled();
      expect(events.addRegistrationPayment).not.toHaveBeenCalled();
    });

    it('reads the scanned one again by its code when someone else changed it and the list has no such row', async () => {
      const { events, scan, settle } = await setup();
      const scanned = await scan();
      events.setAttendance.mockRejectedValue(new ConnectError('stale', Code.Aborted));
      events.listRegistrations.mockResolvedValue(res([reg('r2', 'Kai')]));
      events.registrationByCheckinCode.mockResolvedValue(reg('r1', '阿華', 2));
      named(scanned, '阿華 入場 已到加一').click();
      await settle();
      expect(events.registrationByCheckinCode).toHaveBeenLastCalledWith('code-1');
      expect(text(scanned.querySelector('[role="alert"]'))).toBe(STALE_TEXT);
      expect(named(scanned, '阿華 入場 ×3，已到 2 / 3，點一下加一')).not.toBeNull();
    });

    it('records a payment on the spot through the same dialog as the check-in page', async () => {
      const { events, frame, scan, settle } = await setup();
      const scanned = await scan();
      events.addRegistrationPayment.mockResolvedValue(reg('r1', '阿華', 1, 3, 0n));
      Array.from(scanned.querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '記一筆現場收款')
        ?.click();
      await settle();
      expect(overlay().querySelector<HTMLInputElement>('[data-testid="pay-amount"]')?.value).toBe(
        '900',
      );
      // Money taken at the door is cash, though the event takes transfers too.
      expect(payMethod()).toBe('現金');
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '記下收款')
        ?.click();
      await settle();
      expect(events.addRegistrationPayment).toHaveBeenCalledWith(
        'r1',
        expect.objectContaining({ amount: 900n, method: PaymentMethod.CASH }),
      );
      expect(frame.refresh).toHaveBeenCalled();
      // Nothing more is owed: the tag changes and the button is gone.
      expect(text(scanned.querySelector('ui-tag'))).not.toContain('應補');
      expect(text(scanned)).not.toContain('記一筆現場收款');
    });

    it('goes back to the list on 回名單, and scans afresh the next time', async () => {
      const { el, camera, scan, settle } = await setup();
      await scan();
      (el.querySelector('[data-testid="scan-close"]') as HTMLButtonElement).click();
      await settle();
      expect(el.querySelector('app-scan-panel')).toBeNull();
      expect(camera.close).toHaveBeenCalled();
      await scan();
      expect(camera.open).toHaveBeenCalledTimes(2);
    });

    it('puts the keyboard in the search field after 回名單搜尋', async () => {
      const { el, settle, shown } = await setup({ camera: 'refused' });
      scanButtons(el)[0].click();
      const back = await shown(() =>
        Array.from(el.querySelectorAll<HTMLButtonElement>('app-scan-panel button')).find(
          (b) => text(b) === '回名單搜尋',
        ),
      );
      back.click();
      await settle();
      await new Promise((r) => setTimeout(r));
      expect(el.querySelector('app-scan-panel')).toBeNull();
      expect(document.activeElement).toBe(el.querySelector('[data-testid="registrations-search"]'));
    });
  });

  describe('現場報名', () => {
    const walkIn = (id: string, name: string, attended = 0) =>
      create(RegistrationSchema, {
        id,
        eventId: 'e1',
        walkIn: true,
        walkInName: name,
        contact: { note: '坐前面' },
        items: [{ eventItemId: 'i1', itemName: '入場', quantity: 1, attendedQuantity: attended }],
        summary: { payable: 300n, difference: 300n, status: PaymentStatus.UNPAID },
      });
    const button = (label: string) =>
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button')).find(
        (b) => text(b) === label,
      );
    const open = async (el: HTMLElement, settle: () => Promise<void>) => {
      Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '現場報名')
        ?.click();
      await settle();
    };
    const fill = async (name: string, settle: () => Promise<void>) => {
      const input = overlay().querySelector<HTMLInputElement>('[data-testid="walk-in-name"]');
      if (!input) throw new Error('no name field');
      input.value = name;
      input.dispatchEvent(new Event('input'));
      overlay().querySelector<HTMLButtonElement>('button[aria-label="增加 入場"]')?.click();
      await settle();
    };

    it('tags walk-ins and calls a cleared one 現場報名', async () => {
      const { el } = await setup({
        regs: [walkIn('w1', '小安'), walkIn('w2', ''), reg('r2', 'Kai')],
      });
      expect(text(el.querySelector('[data-registration="w1"] ui-tag.who__tag'))).toBe('現場');
      expect(text(el.querySelector('[data-registration="w1"] .who__name'))).toBe('小安');
      expect(text(el.querySelector('[data-registration="w2"] .who__name'))).toBe('現場報名');
      expect(el.querySelector('[data-registration="r2"] ui-tag.who__tag')).toBeNull();
      expect(named(el, '付款紀錄 現場報名')).not.toBeNull();
    });

    it('titles 付款紀錄 with the typed name, or 現場報名 once cleared', async () => {
      const { el, settle } = await setup({ regs: [walkIn('w1', '小安'), walkIn('w2', '')] });
      for (const name of ['小安', '現場報名']) {
        named(el, `付款紀錄 ${name}`).click();
        await settle();
        expect(text(overlay())).toContain(`付款紀錄：${name}`);
        overlay().querySelector<HTMLButtonElement>('button[aria-label="關閉"]')?.click();
        await settle();
      }
    });

    it.each([
      ['小安', walkIn('w1', '小安'), '退款（退錢給對方）'],
      ['Kai', reg('r2', 'Kai'), '退款（退錢給成員）'],
    ])('words the refund choice for %s', async (name, registration, words) => {
      const { el, settle } = await setup({ regs: [registration] });
      named(el, `付款紀錄 ${name}`).click();
      await settle();
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '記一筆收款')
        ?.click();
      await settle();
      const choice = overlay().querySelector('[data-testid="pay-refund"]')?.closest('ui-choice');
      expect(text(choice as HTMLElement)).toBe(words);
    });

    it('adds one with a name, items and a note, and reads the list again', async () => {
      const { el, events, favorites, settle } = await setup();
      events.addWalkInRegistration.mockResolvedValue(walkIn('w9', '小安'));
      await open(el, settle);
      expect(text(overlay())).toContain('現場報名');
      expect(overlay().querySelector('[data-testid="lookup-id"]')).toBeNull();
      button('建立報名')?.click();
      await settle();
      expect(text(overlay())).toContain('請填寫名字');
      expect(text(overlay())).toContain('至少選一個項目');
      expect(events.addWalkInRegistration).not.toHaveBeenCalled();
      await fill('  小安  ', settle);
      const reads = events.listRegistrations.mock.calls.length;
      button('建立報名')?.click();
      await settle();
      const [eventId, name, items, note] = events.addWalkInRegistration.mock.calls[0];
      expect([eventId, name, note]).toEqual(['e1', '小安', '']);
      expect(
        items.map((s: { eventItemId: string; quantity: number }) => [s.eventItemId, s.quantity]),
      ).toEqual([['i1', 1]]);
      expect(favorites.lookupUser).not.toHaveBeenCalled();
      expect(events.listRegistrations.mock.calls.length).toBeGreaterThan(reads);
      expect(overlay().querySelector('app-walk-in-dialog')).toBeNull();
    });

    it('sends once however often it is pressed while sending', async () => {
      const { el, events, settle } = await setup();
      let finish: (r: Registration) => void = () => undefined;
      events.addWalkInRegistration.mockReturnValue(
        new Promise<Registration>((resolve) => (finish = resolve)),
      );
      await open(el, settle);
      await fill('小安', settle);
      const form = overlay().querySelector('form');
      form?.dispatchEvent(new Event('submit', { cancelable: true }));
      form?.dispatchEvent(new Event('submit', { cancelable: true }));
      button('建立報名')?.click();
      await settle();
      expect(events.addWalkInRegistration).toHaveBeenCalledTimes(1);
      finish(walkIn('w9', '小安'));
      await settle();
    });

    it('says when it cannot tell whether the add went through, reads the list and does not resend', async () => {
      const { el, events, settle } = await setup();
      events.addWalkInRegistration.mockRejectedValue(new ConnectError('', Code.Unavailable));
      await open(el, settle);
      await fill('小安', settle);
      const reads = events.listRegistrations.mock.calls.length;
      button('建立報名')?.click();
      await settle();
      expect(text(overlay())).toContain(UNSURE_ADD_TEXT);
      expect(events.listRegistrations.mock.calls.length).toBeGreaterThan(reads);
      expect(events.addWalkInRegistration).toHaveBeenCalledTimes(1);
    });

    it('shows the server’s refusal and does not read the list for it', async () => {
      const { el, events, settle } = await setup();
      events.addWalkInRegistration.mockRejectedValue(
        new ConnectError('「入場」名額不足', Code.ResourceExhausted),
      );
      await open(el, settle);
      await fill('小安', settle);
      const reads = events.listRegistrations.mock.calls.length;
      button('建立報名')?.click();
      await settle();
      expect(text(overlay())).toContain('名額不足');
      expect(events.listRegistrations.mock.calls.length).toBe(reads);
    });

    it('opens a walk-in’s row for editing and saves it', async () => {
      const { el, events, settle } = await setup({ regs: [walkIn('w1', '小安')] });
      events.updateWalkInRegistration.mockResolvedValue(walkIn('w1', '小美'));
      nameOf(el, 'w1').click();
      await settle();
      expect(overlay().querySelector('[data-testid="lookup-id"]')).toBeNull();
      expect(text(overlay())).toContain('修改報名：小安');
      const input = overlay().querySelector<HTMLInputElement>('[data-testid="walk-in-name"]');
      expect(input?.value).toBe('小安');
      expect(
        overlay().querySelector<HTMLTextAreaElement>('[data-testid="walk-in-note"]')?.value,
      ).toBe('坐前面');
      if (!input) return;
      input.value = '小美';
      input.dispatchEvent(new Event('input'));
      button('儲存修改')?.click();
      await settle();
      expect(events.updateWalkInRegistration).toHaveBeenCalledWith(
        'w1',
        '小美',
        expect.anything(),
        '坐前面',
      );
      expect(events.adjustRegistration).not.toHaveBeenCalled();
    });

    it('removes one after asking, but not once someone has arrived', async () => {
      const { el, events, settle } = await setup({
        regs: [walkIn('w1', '小安'), walkIn('w2', '到了', 1)],
      });
      nameOf(el, 'w2').click();
      await settle();
      expect(button('移除報名')?.disabled).toBe(true);
      button('取消')?.click();
      await settle();
      nameOf(el, 'w1').click();
      await settle();
      button('移除報名')?.click();
      await settle();
      expect(text(overlay())).toContain('移除 小安 的報名？');
      button('移除報名')?.click();
      await settle();
      expect(events.removeRegistration).toHaveBeenCalledWith('w1');
    });

    it('cannot be added on an archived event', async () => {
      const { el } = await setup({ status: LifecycleStatus.ARCHIVED });
      const add = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
        (b) => text(b) === '現場報名',
      );
      expect(add?.disabled).toBe(true);
    });
  });

  it('clears the search and the chip from an empty result', async () => {
    const { el, events, settle } = await setup();
    events.listRegistrations.mockResolvedValue(res([]));
    chip(el, '未付清').click();
    await settle();
    const box = el.querySelector('[data-testid="registrations-search"]') as HTMLInputElement;
    box.value = 'zzz';
    box.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, SEARCH_DELAY_MS + 20));
    await settle();
    expect(text(el.querySelector('ui-empty'))).toBe('沒有符合的報名清除篩選');
    events.listRegistrations.mockResolvedValue(res([reg('r1', '阿華'), reg('r2', 'Kai')]));
    el.querySelector<HTMLButtonElement>('ui-empty button')?.click();
    await settle();
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', { query: '', offset: 0 });
    expect(box.value).toBe('');
    expect(chip(el, '全部').getAttribute('aria-pressed')).toBe('true');
    expect(el.querySelectorAll('[data-registration]')).toHaveLength(2);
  });

  it('has no clear button when nobody has registered', async () => {
    const { el } = await setup({ regs: [] });
    expect(text(el.querySelector('ui-empty'))).toBe('還沒有人報名');
    expect(el.querySelector('ui-empty button')).toBeNull();
  });
});
