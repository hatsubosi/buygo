import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampDate, timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type Announcement, AnnouncementSchema } from '../../../core/api/gen/buygo/v1/user_pb';
import { AdminAnnouncementsService } from '../../../core/user/admin-announcements.service';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { AdminAnnouncementsComponent } from './admin-announcements.component';
import { ANNOUNCEMENT_TICK_MS, type AnnouncementPayload } from './announcement-view';

const NOW = new Date('2026-12-12T02:00:00Z');
const DAY = 24 * 60 * 60 * 1000;
const ts = (ms: number) => timestampFromDate(new Date(NOW.getTime() + ms));

const shown = create(AnnouncementSchema, {
  id: 'shown',
  title: '12/1 起轉帳帳號更換',
  body: '舊帳號停用',
  pinned: true,
  startsAt: ts(-DAY),
  endsAt: ts(3 * DAY),
});
const ended = create(AnnouncementSchema, {
  id: 'ended',
  title: '系統維護',
  startsAt: ts(-5 * DAY),
  endsAt: ts(-DAY),
});
const scheduled = create(AnnouncementSchema, {
  id: 'scheduled',
  title: '春節期間暫停出貨',
  startsAt: ts(DAY),
});
// The server's order: pinned first, then newest start; the page must not re-sort it.
const SERVER_ORDER = [shown, scheduled, ended];

interface Setup {
  rows?: Announcement[];
  listError?: Error;
  phone?: boolean;
}

async function setup({ rows = SERVER_ORDER, listError, phone = false }: Setup = {}) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: phone && query.includes('899'),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
  const service = {
    list: vi.fn(() =>
      listError ? Promise.reject(listError) : Promise.resolve({ rows, total: rows.length }),
    ),
    create: vi.fn((_payload: AnnouncementPayload) => Promise.resolve(undefined)),
    update: vi.fn((_id: string, _payload: AnnouncementPayload) => Promise.resolve(undefined)),
    delete: vi.fn((_id: string) => Promise.resolve()),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: '**', children: [] }]),
      { provide: AdminAnnouncementsService, useValue: service },
    ],
  });
  // The tab of this page is the one the router is on.
  await TestBed.inject(Router).navigateByUrl('/admin/announcements');
  const fixture = TestBed.createComponent(AdminAnnouncementsComponent);
  await settle(fixture);
  return {
    fixture,
    el: fixture.nativeElement as HTMLElement,
    service,
    toast: TestBed.inject(UiToastService),
  };
}

async function settle(fixture: ComponentFixture<unknown>) {
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
}

const dialog = () => document.querySelector<HTMLElement>('.ui-dialog');
const rowsOf = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLElement>('button[data-announcement]'));
const titleOf = (row: HTMLElement) =>
  row.querySelector('[data-testid="announcement-title"]')?.textContent?.trim();
/** The row of the announcement with this title: pressing it edits that announcement. */
const rowOf = (el: HTMLElement, title: string) => rowsOf(el).find((r) => titleOf(r) === title);
const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
const field = (root: ParentNode, name: string) =>
  root.querySelector<HTMLInputElement | HTMLTextAreaElement>(`[data-field="${name}"]`)!;

function type(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

async function click(fixture: ComponentFixture<unknown>, target: HTMLElement | undefined) {
  target!.click();
  await settle(fixture);
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] });
  vi.setSystemTime(NOW);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('AdminAnnouncementsComponent: the list', () => {
  it('asks the server for every announcement and shows them in its order', async () => {
    const { el, service } = await setup();
    expect(service.list).toHaveBeenCalledTimes(1);
    expect(rowsOf(el).map(titleOf)).toEqual([
      '12/1 起轉帳帳號更換',
      '春節期間暫停出貨',
      '系統維護',
    ]);
  });

  it('shows the period, the 置頂 tag of a pinned one, and the status word of each row', async () => {
    const { el } = await setup();
    const cells = rowsOf(el).map((r) => [
      r.querySelector('[data-testid="announcement-period"]')!.textContent!.trim(),
      r.querySelector('.name ui-chip')?.textContent?.trim() ?? null,
      r.querySelector('.status')!.textContent!.trim(),
    ]);
    expect(cells).toEqual([
      ['12/11 起 · 到 12/15', '置頂', '顯示中'],
      ['12/13 起 · 沒有結束時間', null, '還沒開始'],
      ['12/07 起 · 到 12/11', null, '已結束'],
    ]);
  });

  it('uses only the three status words', async () => {
    const { el } = await setup();
    const text = el.textContent!;
    for (const word of ['顯示中', '還沒開始', '已結束']) expect(text).toContain(word);
    for (const word of ['已發佈', '排程中', '已下架']) expect(text).not.toContain(word);
  });

  it('makes each row a button whose name has its title, with 刪除 only inside the form', async () => {
    const { el } = await setup();
    const row = rowsOf(el)[0];
    expect(row.tagName).toBe('BUTTON');
    // A row opens the form: it ends in the arrow every list shares.
    expect(rowsOf(el).every((r) => r.classList.contains('ui-go'))).toBe(true);
    expect(row.textContent).toContain('12/1 起轉帳帳號更換');
    expect(rowsOf(el).every((r) => r.querySelector('button') === null)).toBe(true);
    expect(button(el, '刪除')).toBeUndefined();
    expect(button(el, '編輯')).toBeUndefined();
  });

  it('is a framed list of rows, not a table, with the count line under it', async () => {
    const { el } = await setup();
    expect(el.querySelector('table')).toBeNull();
    expect(el.querySelector('.ui-rows')).not.toBeNull();
    expect(el.querySelector('ui-more .count')?.textContent).toBe(
      '共 3 則。點一列就是編輯，刪除在編輯裡。',
    );
  });

  it('moves the status words as the clock passes a boundary, once a minute', async () => {
    const { fixture, el } = await setup();
    expect(rowsOf(el)[1].textContent).toContain('還沒開始');
    // The clock passes the start; the words follow at the next minute tick.
    vi.setSystemTime(timestampDate(scheduled.startsAt!));
    await vi.advanceTimersByTimeAsync(ANNOUNCEMENT_TICK_MS - 1);
    fixture.detectChanges();
    expect(rowsOf(el)[1].textContent).toContain('還沒開始');
    await vi.advanceTimersByTimeAsync(1);
    fixture.detectChanges();
    expect(rowsOf(el)[1].textContent).toContain('顯示中');
  });

  it('reads the clock again with every reload, so one published at this minute shows at once', async () => {
    const { fixture, el, service } = await setup();
    const justNow = create(AnnouncementSchema, {
      id: 'new',
      title: '剛發佈',
      startsAt: timestampFromDate(new Date(NOW.getTime() + 30_000)),
    });
    // The page loaded at NOW; 30 s later (no minute tick yet) a reload brings the new row.
    vi.setSystemTime(new Date(NOW.getTime() + 40_000));
    service.list.mockResolvedValueOnce({ rows: [justNow], total: 1 });
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(el, '刪除'));
    await click(fixture, button(dialog()!, '刪除'));
    expect(rowsOf(el)[0].textContent).toContain('顯示中');
  });

  it('says so when there are none, and when the list cannot be read', async () => {
    const empty = await setup({ rows: [] });
    expect(empty.el.textContent).toContain('還沒有公告');
    TestBed.resetTestingModule();
    const failed = await setup({ listError: new ConnectError('boom', Code.Internal) });
    expect(failed.el.textContent).toContain('讀取失敗');
    expect(button(failed.el, '再試一次')).toBeDefined();
    failed.service.list.mockResolvedValueOnce({ rows: [shown], total: 1 });
    await click(failed.fixture, button(failed.el, '再試一次'));
    expect(rowsOf(failed.el)).toHaveLength(1);
  });

  it('has the heading and the tab bar with the announcement tab current', async () => {
    const { el } = await setup();
    expect(el.querySelector('h1')?.textContent).toBe('系統管理');
    const tabs = Array.from(el.querySelectorAll('nav[aria-label="系統管理分頁"] a'));
    expect(tabs.map((a) => a.textContent?.trim())).toEqual([
      '使用者',
      '所有團購',
      '所有活動',
      '模板',
      '公告',
    ]);
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('公告');
  });
});

describe('AdminAnnouncementsComponent: create and edit (desktop panel)', () => {
  it('shows the create form beside the list, with no 新增公告 button', async () => {
    const { el } = await setup();
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
    expect(button(el, '發佈')).toBeDefined();
    expect(button(el, '新增公告')).toBeUndefined();
  });

  it('publishes, reloads the list from the server, and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    type(field(el, 'title'), '新公告');
    await click(fixture, button(el, '發佈'));
    expect(service.create).toHaveBeenCalledTimes(1);
    expect(service.create.mock.calls[0][0]).toMatchObject({ title: '新公告', pinned: false });
    expect(service.list).toHaveBeenCalledTimes(2);
    expect(toast.current()?.message).toBe('已發佈');
  });

  it('puts the editing row into the form with every field, and saves with its id', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, rowOf(el, '12/1 起轉帳帳號更換'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('編輯公告');
    expect(field(el, 'title').value).toBe('12/1 起轉帳帳號更換');
    expect(field(el, 'body').value).toBe('舊帳號停用');
    expect(field(el, 'startsAt').value).toBe('2026-12-11T10:00');
    expect(field(el, 'endsAt').value).toBe('2026-12-15T10:00');
    expect(el.querySelector<HTMLInputElement>('input[type=checkbox]')!.checked).toBe(true);

    type(field(el, 'title'), '改過');
    await click(fixture, button(el, '儲存'));
    const [id, payload] = service.update.mock.calls[0];
    expect(id).toBe('shown');
    expect(payload.title).toBe('改過');
    expect(payload.startsAt).toBe(shown.startsAt);
    expect(payload.endsAt).toBe(shown.endsAt);
    expect(service.list).toHaveBeenCalledTimes(2);
    expect(toast.current()?.message).toBe('已儲存');
    // Back to creating.
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
    expect(field(el, 'title').value).toBe('');
  });

  it('取消 while editing goes back to creating without a question when nothing changed', async () => {
    const { fixture, el } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('編輯公告');
    await click(fixture, button(el, '取消'));
    expect(dialog()).toBeNull();
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
  });

  it('keeps the input and shows the server error beside the button', async () => {
    const { fixture, el, service, toast } = await setup();
    service.create.mockRejectedValueOnce(new ConnectError('boom', Code.Unavailable));
    type(field(el, 'title'), '新公告');
    type(field(el, 'body'), '內文');
    await click(fixture, button(el, '發佈'));
    expect(el.querySelector('form [role="alert"]')?.textContent).toContain(
      '連不上伺服器，請再試一次',
    );
    expect(field(el, 'title').value).toBe('新公告');
    expect(field(el, 'body').value).toBe('內文');
    expect(service.list).toHaveBeenCalledTimes(1);
    expect(toast.current()).toBeNull();
  });

  it('shows the sentence the server wrote for a refused field', async () => {
    const { fixture, el, service } = await setup();
    service.create.mockRejectedValueOnce(
      new ConnectError('ends_at 必須晚於 starts_at', Code.InvalidArgument),
    );
    type(field(el, 'title'), '新公告');
    await click(fixture, button(el, '發佈'));
    expect(el.querySelector('form [role="alert"]')?.textContent).toContain(
      'ends_at 必須晚於 starts_at',
    );
  });

  it('asks before 編輯 on another row throws away typed input; 取消 keeps it', async () => {
    const { fixture, el } = await setup();
    type(field(el, 'title'), '寫到一半');
    await click(fixture, rowOf(el, '系統維護'));
    expect(dialog()?.textContent).toContain('放棄尚未儲存的內容？');
    expect(field(el, 'title').value).toBe('寫到一半');

    await click(fixture, button(dialog()!, '取消'));
    expect(dialog()).toBeNull();
    expect(field(el, 'title').value).toBe('寫到一半');
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
  });

  it('switches to the other row once the user agrees to drop the input', async () => {
    const { fixture, el } = await setup();
    type(field(el, 'title'), '寫到一半');
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(dialog()!, '放棄修改'));
    expect(dialog()).toBeNull();
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('編輯公告');
    expect(field(el, 'title').value).toBe('系統維護');
  });

  it('also asks before 取消 drops edits', async () => {
    const { fixture, el } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    type(field(el, 'title'), '改了一半');
    await click(fixture, button(el, '取消'));
    expect(dialog()?.textContent).toContain('放棄尚未儲存的內容？');
    await click(fixture, button(dialog()!, '放棄修改'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
    expect(field(el, 'title').value).toBe('');
  });
});

describe('AdminAnnouncementsComponent: delete', () => {
  it('asks first, with 取消 focused and a danger button, and sends nothing on 取消', async () => {
    const { fixture, el, service } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(el, '刪除'));
    const d = dialog()!;
    expect(d.textContent).toContain('刪除這則公告？');
    expect(d.textContent).toContain('首頁');
    expect(d.textContent).toContain('無法復原');
    expect(d.querySelector('button.ui-btn--danger')?.textContent?.trim()).toBe('刪除');
    expect(document.activeElement?.textContent?.trim()).toBe('取消');
    await click(fixture, button(d, '取消'));
    expect(dialog()).toBeNull();
    expect(service.delete).not.toHaveBeenCalled();
    expect(service.list).toHaveBeenCalledTimes(1);
  });

  it('deletes by id, reloads the list and says so', async () => {
    const { fixture, el, service, toast } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(el, '刪除'));
    service.list.mockResolvedValueOnce({ rows: [shown, scheduled], total: 2 });
    await click(fixture, button(dialog()!, '刪除'));
    expect(service.delete).toHaveBeenCalledWith('ended');
    expect(service.list).toHaveBeenCalledTimes(2);
    expect(rowsOf(el)).toHaveLength(2);
    expect(toast.current()?.message).toBe('已刪除');
    expect(dialog()).toBeNull();
  });

  it('returns the form to creating when the announcement being edited is deleted', async () => {
    const { fixture, el } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('編輯公告');
    await click(fixture, button(el, '刪除'));
    await click(fixture, button(dialog()!, '刪除'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('新增公告');
    expect(field(el, 'title').value).toBe('');
  });

  it('keeps the form as it was when the question is answered with 取消', async () => {
    const { fixture, el } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(el, '刪除'));
    await click(fixture, button(dialog()!, '取消'));
    expect(el.querySelector('ui-sheet h2')?.textContent).toBe('編輯公告');
    expect(field(el, 'title').value).toBe('系統維護');
  });

  it('says it is already gone when someone else deleted it, and reloads', async () => {
    const { fixture, el, service } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(el, '刪除'));
    service.delete.mockRejectedValueOnce(new ConnectError('not found', Code.NotFound));
    service.list.mockResolvedValueOnce({ rows: [shown, scheduled], total: 2 });
    await click(fixture, button(dialog()!, '刪除'));
    expect(dialog()?.textContent).toContain('這則公告已經被刪除了，列表已更新');
    expect(service.list).toHaveBeenCalledTimes(2);
    expect(rowsOf(el)).toHaveLength(2);
  });

  it('says it is already gone when someone else deleted the one being edited', async () => {
    const { fixture, el, service } = await setup();
    await click(fixture, rowOf(el, '系統維護'));
    type(field(el, 'title'), '系統維護 改');
    service.update.mockRejectedValueOnce(new ConnectError('not found', Code.NotFound));
    service.list.mockResolvedValueOnce({ rows: [shown, scheduled], total: 2 });
    await click(fixture, button(el, '儲存'));
    expect(el.querySelector('form [role="alert"]')?.textContent).toContain(
      '這則公告已經被刪除了，列表已更新',
    );
    expect(field(el, 'title').value).toBe('系統維護 改');
    expect(rowsOf(el)).toHaveLength(2);
  });
});

describe('AdminAnnouncementsComponent: phone (bottom sheet)', () => {
  it('has a 新增公告 button instead of the panel, which opens the form in a sheet', async () => {
    const { fixture, el } = await setup({ phone: true });
    expect(el.querySelector('form')).toBeNull();
    await click(fixture, button(el, '新增公告'));
    const sheet = dialog()!;
    expect(sheet.classList.contains('ui-dialog--sheet')).toBe(true);
    expect(sheet.querySelector('.ui-dialog__title')?.textContent).toBe('新增公告');
    expect(sheet.querySelectorAll('form')).toHaveLength(1);
    expect(sheet.querySelector('ui-sheet')).toBeNull();
    expect(button(sheet, '發佈')).toBeDefined();
  });

  it('opens 編輯 prefilled in the same sheet, and closes it after saving', async () => {
    const { fixture, el, service, toast } = await setup({ phone: true });
    await click(fixture, rowOf(el, '系統維護'));
    const sheet = dialog()!;
    expect(sheet.querySelector('.ui-dialog__title')?.textContent).toBe('編輯公告');
    expect(field(sheet, 'title').value).toBe('系統維護');
    type(field(sheet, 'title'), '系統維護 改');
    await click(fixture, button(sheet, '儲存'));
    expect(service.update).toHaveBeenCalledTimes(1);
    expect(dialog()).toBeNull();
    expect(service.list).toHaveBeenCalledTimes(2);
    expect(toast.current()?.message).toBe('已儲存');
  });

  it('deletes from the sheet: it closes, then the question comes up, then the call', async () => {
    const { fixture, el, service, toast } = await setup({ phone: true });
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(dialog()!, '刪除'));
    expect(dialog()?.classList.contains('ui-dialog--sheet')).toBe(false);
    expect(dialog()?.textContent).toContain('刪除這則公告？');
    expect(service.delete).not.toHaveBeenCalled();
    await click(fixture, button(dialog()!, '刪除'));
    expect(service.delete).toHaveBeenCalledWith('ended');
    expect(toast.current()?.message).toBe('已刪除');
    expect(dialog()).toBeNull();
  });

  it('keeps the sheet open with the input when saving fails', async () => {
    const { fixture, el, service } = await setup({ phone: true });
    service.create.mockRejectedValueOnce(new ConnectError('boom', Code.Internal));
    await click(fixture, button(el, '新增公告'));
    type(field(dialog()!, 'title'), '要發佈的');
    await click(fixture, button(dialog()!, '發佈'));
    expect(dialog()).not.toBeNull();
    expect(field(dialog()!, 'title').value).toBe('要發佈的');
    expect(dialog()!.textContent).toContain('操作失敗，請再試一次');
  });

  it('有 取消 in the sheet when editing, which closes it', async () => {
    const { fixture, el } = await setup({ phone: true });
    await click(fixture, rowOf(el, '系統維護'));
    await click(fixture, button(dialog()!, '取消'));
    expect(dialog()).toBeNull();
  });
});
