import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  AdminUserSchema,
  LoginProvider,
  MeSchema,
  UserRole,
  type AdminUser,
} from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { Busy } from '../../../core/layout/busy';
import { AdminUsersService, type UserListQuery } from '../../../core/user/admin-users.service';
import {
  activityText,
  AdminUsersComponent,
  changeErrorText,
  providersText,
} from './admin-users.component';

const person = (
  id: string,
  name: string,
  extra: Partial<Omit<AdminUser, '$typeName'>> = {},
): AdminUser => create(AdminUserSchema, { id, displayName: name, role: UserRole.USER, ...extra });

async function setup(list: AdminUser[] | Error, total = list instanceof Error ? 0 : list.length) {
  const service = {
    list: vi.fn((_query: UserListQuery) =>
      list instanceof Error ? Promise.reject(list) : Promise.resolve({ users: list, total }),
    ),
    updateRole: vi.fn(),
    setSuspended: vi.fn(),
  };
  const auth = { user: signal(create(MeSchema, { id: 'me', role: UserRole.SYSADMIN })) };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: '**', children: [] }]),
      { provide: AdminUsersService, useValue: service },
      { provide: AuthService, useValue: auth },
    ],
  });
  // The tab of this page is the one the router is on.
  await TestBed.inject(Router).navigateByUrl('/admin/users');
  const fixture = TestBed.createComponent(AdminUsersComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, service };
}

const dialog = () => document.querySelector('ui-confirm-dialog');
const button = (root: ParentNode, text: string) =>
  Array.from(root.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);

afterEach(() => {
  // Leave no dialog behind for the next test.
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('AdminUsersComponent', () => {
  it('has the heading and the tab bar of 系統管理 with 使用者 current', async () => {
    const { el } = await setup([person('u1', '小明')]);
    expect(el.querySelector('h1')?.textContent).toBe('系統管理');
    const tabs = Array.from(el.querySelectorAll('nav[aria-label="系統管理分頁"] a'));
    expect(tabs.map((a) => a.textContent?.trim())).toEqual([
      '使用者',
      '所有團購',
      '所有活動',
      '模板',
      '公告',
    ]);
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('使用者');
  });

  it('lists each user with role and suspended state', async () => {
    const { el } = await setup([
      person('u1', '小明'),
      person('u2', '路人甲', { suspendedAt: timestampFromDate(new Date()) }),
    ]);
    const rows = el.querySelectorAll('[data-testid^="user-"]');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('正常');
    expect(rows[1].textContent).toContain('已停權');
    expect(rows[1].textContent).toContain('解除停權');
    expect(el.textContent).toContain('顯示 2 位，共 2 位。');
  });

  it('shows the empty and error states, with different words for a filter', async () => {
    const empty = await setup([]);
    expect(empty.el.textContent).toContain('還沒有使用者');
    TestBed.resetTestingModule();
    const failed = await setup(new ConnectError('boom', Code.Internal));
    expect(failed.el.textContent).toContain('讀取失敗');
    expect(failed.el.textContent).toContain('再試一次');
  });

  it('loads more with the next offset', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A'), person('u2', 'B')], 3);
    expect(el.textContent).toContain('顯示 2 位，共 3 位。');
    service.list.mockResolvedValueOnce({ users: [person('u3', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(service.list).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 2 }));
    expect(el.querySelectorAll('[data-testid^="user-"]')).toHaveLength(3);
    expect(button(el, '載入更多')).toBeUndefined();
  });

  it('disables the role and suspend controls on your own row', async () => {
    const { el } = await setup([person('me', '我自己'), person('u2', '小明')]);
    const rows = el.querySelectorAll('[data-testid^="user-"]');
    expect(rows[0].querySelector<HTMLSelectElement>('select')!.disabled).toBe(true);
    expect(rows[0].querySelector<HTMLButtonElement>('button')!.disabled).toBe(true);
    expect(rows[1].querySelector<HTMLButtonElement>('button')!.disabled).toBe(false);
    expect(rows[1].querySelector<HTMLSelectElement>('select')!.disabled).toBe(false);
  });

  it('suspends only after the confirm dialog, then shows the saved state', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    service.setSuspended.mockResolvedValue(
      person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) }),
    );
    el.querySelector<HTMLButtonElement>('[data-testid^="user-"] button')!.click();
    await fixture.whenStable();
    expect(service.setSuspended).not.toHaveBeenCalled();
    expect(dialog()?.textContent).toContain('停權「小明」？');

    button(dialog()!, '停權')!.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(service.setSuspended).toHaveBeenCalledWith('u2', true);
    expect(el.querySelector('[data-testid^="user-"]')!.textContent).toContain('已停權');
  });

  it('says you cannot change yourself when the backend refuses', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    service.setSuspended.mockRejectedValue(new ConnectError('self', Code.FailedPrecondition));
    el.querySelector<HTMLButtonElement>('[data-testid^="user-"] button')!.click();
    await fixture.whenStable();
    button(dialog()!, '停權')!.click();
    await fixture.whenStable();
    expect(dialog()?.textContent).toContain('不能變更自己');
    expect(el.querySelector('[data-testid^="user-"]')!.textContent).toContain('正常');
  });

  it('puts the old role back when the role change is cancelled', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    const select = el.querySelector<HTMLSelectElement>('[data-testid^="user-"] select')!;
    select.value = String(UserRole.ORGANIZER);
    select.dispatchEvent(new Event('change'));
    await fixture.whenStable();
    expect(dialog()?.textContent).toContain('改為主辦人');

    button(dialog()!, '取消')!.click();
    await fixture.whenStable();
    expect(service.updateRole).not.toHaveBeenCalled();
    expect(select.value).toBe(String(UserRole.USER));
  });
});

const select = (el: HTMLElement, name: string) =>
  el.querySelector<HTMLSelectElement>(`select[aria-label="${name}"]`)!;
const rowOf = (el: HTMLElement, name: string) =>
  el.querySelector<HTMLElement>(`[data-testid="user-${name}"]`)!;
const settle = async (fixture: { whenStable(): Promise<unknown>; detectChanges(): void }) => {
  await fixture.whenStable();
  fixture.detectChanges();
};
const typeSearch = async (el: HTMLElement, value: string) => {
  const input = el.querySelector<HTMLInputElement>('input[type="search"]')!;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await new Promise((r) => setTimeout(r, 400));
};
const pressChip = (el: HTMLElement, label: string) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('ui-filters button'))
    .find((b) => b.textContent?.trim() === label)!
    .click();
const choose = (select: HTMLSelectElement, value: string | number) => {
  select.value = String(value);
  select.dispatchEvent(new Event('change'));
};

describe('AdminUsersComponent row controls (the phone sheet moved here)', () => {
  it('shows email, login and join date under the name, and 經營中', async () => {
    const t = await setup([
      person('u2', '小明', {
        email: 'ming@example.com',
        managedCount: 2,
        linkedProviders: [LoginProvider.DISCORD],
        createdAt: timestampFromDate(new Date('2026-08-31T17:30:00Z')),
      }),
    ]);
    const text = rowOf(t.el, '小明').textContent!;
    expect(text).toContain('小明');
    expect(text).toContain('ming@example.com，Discord，2026/09/01 加入');
    expect(text).toContain('管理 2 個團購或活動');
    expect(text).toContain('正常');
  });

  it('changes the role after the confirm dialog', async () => {
    const t = await setup([person('u2', '小明')]);
    t.service.updateRole.mockResolvedValue(person('u2', '小明', { role: UserRole.ORGANIZER }));
    choose(select(t.el, '小明的角色'), UserRole.ORGANIZER);
    await settle(t.fixture);
    expect(t.service.updateRole).not.toHaveBeenCalled();
    button(dialog()!, '改為主辦人')!.click();
    await settle(t.fixture);
    expect(t.service.updateRole).toHaveBeenCalledWith('u2', UserRole.ORGANIZER);
    expect(select(t.el, '小明的角色').value).toBe(String(UserRole.ORGANIZER));
  });

  it('suspends after the confirm dialog', async () => {
    const t = await setup([person('u2', '小明')]);
    t.service.setSuspended.mockResolvedValue(
      person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) }),
    );
    t.el.querySelector<HTMLButtonElement>('button[aria-label="停權：小明"]')!.click();
    await settle(t.fixture);
    expect(t.service.setSuspended).not.toHaveBeenCalled();
    button(dialog()!, '停權')!.click();
    await settle(t.fixture);
    expect(t.service.setSuspended).toHaveBeenCalledWith('u2', true);
  });

  it('lets nobody change themselves, and says so', async () => {
    const t = await setup([person('me', '我自己')]);
    expect(select(t.el, '我自己的角色').disabled).toBe(true);
    expect(
      t.el.querySelector<HTMLButtonElement>('button[aria-label="停權：我自己"]')!.disabled,
    ).toBe(true);
    expect(t.el.textContent).toContain('不能變更自己的角色或停權狀態');
  });
});

describe('AdminUsersComponent list', () => {
  it('has the columns of the header', async () => {
    const { el } = await setup([person('u1', '小明')]);
    const heads = Array.from(el.querySelectorAll('.head span')).map((h) => h.textContent?.trim());
    expect(heads).toEqual(['使用者', '經營中', '角色', '']);
    expect(el.querySelector('table')).toBeNull();
  });

  it('shows the email on the quiet line, and no email when there is none', async () => {
    const { el } = await setup([
      person('u1', '小明', { email: 'ming@example.com' }),
      person('u2', '阿華'),
    ]);
    expect(rowOf(el, '小明').querySelector('.line')?.textContent?.trim()).toBe('ming@example.com');
    expect(rowOf(el, '阿華').querySelector('.line')?.textContent?.trim()).toBe('');
  });

  it('lists providers in the order Discord, LINE, Google whatever the server sends', async () => {
    expect(providersText([LoginProvider.GOOGLE, LoginProvider.LINE, LoginProvider.DISCORD])).toBe(
      'Discord、LINE、Google',
    );
    expect(providersText([LoginProvider.LINE, LoginProvider.DISCORD])).toBe('Discord、LINE');
    expect(providersText([LoginProvider.GOOGLE])).toBe('Google');
    expect(providersText([LoginProvider.DEV, LoginProvider.GOOGLE])).toBe('Google、假登入');
    expect(providersText([LoginProvider.DEV])).toBe('假登入');
    expect(providersText([])).toBe('—');
    const { el } = await setup([
      person('u1', '小明', { linkedProviders: [LoginProvider.LINE, LoginProvider.DISCORD] }),
    ]);
    expect(rowOf(el, '小明').querySelector('.line')?.textContent?.trim()).toBe('Discord、LINE');
  });

  it('shows the join date as Taipei time', async () => {
    // 2026-08-31 17:30 UTC is already 09/01 in Taipei.
    const { el } = await setup([
      person('u1', '小明', { createdAt: timestampFromDate(new Date('2026-08-31T17:30:00Z')) }),
      person('u2', '阿華'),
    ]);
    expect(rowOf(el, '小明').querySelector('.line')?.textContent?.trim()).toBe('2026/09/01 加入');
    expect(rowOf(el, '阿華').querySelector('.line')?.textContent?.trim()).toBe('');
  });

  it('writes 經營中 for every combination of the three counts', () => {
    const a = (g: number, e: number, m: number) =>
      activityText(person('x', 'x', { groupBuysCreated: g, eventsCreated: e, managedCount: m }));
    expect(a(3, 1, 0)).toBe('創建 3 個團購、1 個活動');
    expect(a(3, 1, 2)).toBe('創建 3 個團購、1 個活動，管理 2 個團購或活動');
    expect(a(0, 1, 0)).toBe('創建 1 個活動');
    expect(a(2, 0, 4)).toBe('創建 2 個團購，管理 4 個團購或活動');
    expect(a(0, 0, 2)).toBe('管理 2 個團購或活動');
    expect(a(0, 0, 0)).toBe('沒有經營中的');
  });

  it('tones the state and keeps the labels 正常 and 已停權', async () => {
    const { el } = await setup([
      person('u1', '小明'),
      person('u2', '路人甲', { suspendedAt: timestampFromDate(new Date()) }),
    ]);
    expect(rowOf(el, '小明').querySelector('ui-tag')?.className).toContain('tone-selected');
    expect(rowOf(el, '路人甲').querySelector('ui-tag')?.className).toContain('tone-danger');
  });
});

describe('AdminUsersComponent filters', () => {
  const lastCall = (service: { list: { mock: { calls: unknown[][] } } }) =>
    service.list.mock.calls.at(-1)![0];
  const chip = (el: HTMLElement, label: string) =>
    Array.from(el.querySelectorAll<HTMLButtonElement>('ui-filters button')).find(
      (b) => b.textContent?.trim() === label,
    )!;
  const press = (el: HTMLElement, label: string) => chip(el, label).click();

  it('keeps the rows on screen while another filter is read, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, fixture, service } = await setup([person('u1', 'A'), person('u2', 'B')]);
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: { users: AdminUser[]; total: number }) => void;
    service.list.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    press(el, '主辦人');
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('[data-testid="user-A"]')).not.toBeNull();
    expect(el.querySelector('.list')?.classList).toContain('ui-reread');
    answer({ users: [person('u1', 'A')], total: 1 });
    await settle(fixture);
    reread.mockRestore();
  });

  it('has the placeholder, accessible name and the five filters', async () => {
    const { el } = await setup([person('u1', '小明')]);
    expect(el.querySelector('input[type="search"]')!.getAttribute('placeholder')).toBe(
      '搜尋顯示名稱或 Email',
    );
    expect(el.textContent).toContain('搜尋使用者');
    const labels = Array.from(el.querySelectorAll('ui-filters button')).map((b) =>
      b.textContent?.trim(),
    );
    expect(labels).toEqual(['全部', '使用者', '主辦人', '系統管理員', '已停權']);
    expect(chip(el, '全部').getAttribute('aria-pressed')).toBe('true');
  });

  it('asks for every state first, then suspended only, and keeps it for 載入更多', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A'), person('u2', 'B')], 3);
    expect(lastCall(service)).toMatchObject({ suspendedOnly: false, offset: 0 });
    press(el, '已停權');
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({
      role: UserRole.UNSPECIFIED,
      suspendedOnly: true,
      offset: 0,
    });
    service.list.mockResolvedValueOnce({ users: [person('u3', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({ suspendedOnly: true, offset: 2 });
  });

  it('asks for one role with suspendedOnly false, and 載入更多 sends search and role', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A'), person('u2', 'B')], 3);
    await typeSearch(el, ' 小 ');
    press(el, '主辦人');
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({
      query: '小',
      role: UserRole.ORGANIZER,
      suspendedOnly: false,
      offset: 0,
    });
    expect(chip(el, '主辦人').getAttribute('aria-pressed')).toBe('true');
    service.list.mockResolvedValueOnce({ users: [person('u3', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({
      query: '小',
      role: UserRole.ORGANIZER,
      suspendedOnly: false,
      offset: 2,
    });
  });

  it('a role and 已停權 replace each other', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A')]);
    press(el, '系統管理員');
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({ role: UserRole.SYSADMIN, suspendedOnly: false });
    press(el, '已停權');
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({ role: UserRole.UNSPECIFIED, suspendedOnly: true });
    press(el, '全部');
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({ role: UserRole.UNSPECIFIED, suspendedOnly: false });
  });

  it('clears the filter and the search with 清除篩選', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A')]);
    press(el, '系統管理員');
    await settle(fixture);
    service.list.mockResolvedValue({ users: [], total: 0 });
    await typeSearch(el, 'zzz');
    await settle(fixture);
    expect(el.textContent).toContain('沒有符合條件的使用者');
    service.list.mockResolvedValue({ users: [person('u1', 'A')], total: 1 });
    button(el, '清除篩選')!.click();
    await settle(fixture);
    expect(lastCall(service)).toMatchObject({
      query: '',
      role: UserRole.UNSPECIFIED,
      suspendedOnly: false,
    });
    expect(el.querySelector<HTMLInputElement>('input[type="search"]')!.value).toBe('');
    expect(chip(el, '全部').getAttribute('aria-pressed')).toBe('true');
  });
});

describe('AdminUsersComponent after a change', () => {
  it('keeps the row and does not reload while no filter is active', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    service.setSuspended.mockResolvedValue(
      person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) }),
    );
    button(rowOf(el, '小明'), '停權')!.click();
    await settle(fixture);
    button(dialog()!, '停權')!.click();
    await settle(fixture);
    expect(service.list).toHaveBeenCalledTimes(1);
    expect(rowOf(el, '小明').textContent).toContain('已停權');
  });

  it('reloads when a restored user no longer matches 已停權', async () => {
    const suspended = person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) });
    const { el, fixture, service } = await setup([suspended], 1);
    pressChip(el, '已停權');
    await settle(fixture);
    service.setSuspended.mockResolvedValue(person('u2', '小明'));
    service.list.mockResolvedValue({ users: [], total: 0 });
    const before = service.list.mock.calls.length;
    button(rowOf(el, '小明'), '解除停權')!.click();
    await settle(fixture);
    button(dialog()!, '解除停權')!.click();
    await settle(fixture);
    expect(service.list.mock.calls.length).toBe(before + 1);
    expect(service.list).toHaveBeenLastCalledWith(
      expect.objectContaining({ suspendedOnly: true, offset: 0 }),
    );
    expect(el.textContent).toContain('沒有符合條件的使用者');
  });

  it('reloads when a changed role no longer matches the role filter, and the count follows', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明'), person('u3', '阿華')], 2);
    pressChip(el, '使用者');
    await settle(fixture);
    service.updateRole.mockResolvedValue(person('u2', '小明', { role: UserRole.ORGANIZER }));
    service.list.mockResolvedValue({ users: [person('u3', '阿華')], total: 1 });
    choose(select(el, '小明的角色'), UserRole.ORGANIZER);
    await settle(fixture);
    button(dialog()!, '改為主辦人')!.click();
    await settle(fixture);
    expect(service.list).toHaveBeenLastCalledWith(
      expect.objectContaining({ role: UserRole.USER, offset: 0 }),
    );
    expect(el.querySelectorAll('[data-testid^="user-"]')).toHaveLength(1);
    expect(el.textContent).toContain('顯示 1 位，共 1 位。');
  });

  it('does not reload when the changed row still matches the filter', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    pressChip(el, '使用者');
    await settle(fixture);
    const before = service.list.mock.calls.length;
    service.setSuspended.mockResolvedValue(
      person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) }),
    );
    button(rowOf(el, '小明'), '停權')!.click();
    await settle(fixture);
    button(dialog()!, '停權')!.click();
    await settle(fixture);
    expect(service.list.mock.calls.length).toBe(before);
  });

  it('pages from the reloaded list: 載入更多 after a row left skips and doubles no one', async () => {
    const all = ['A', 'B', 'C', 'D'].map((n, i) =>
      person(`u${i}`, n, { suspendedAt: timestampFromDate(new Date()) }),
    );
    const { el, fixture, service } = await setup(all.slice(0, 2), 4);
    pressChip(el, '已停權');
    await settle(fixture);
    // B is restored; the server now has A, C, D suspended.
    service.setSuspended.mockResolvedValue(person('u1', 'B'));
    service.list.mockImplementation(async (q: { offset: number }) => {
      const now = [all[0], all[2], all[3]];
      return { users: now.slice(q.offset, q.offset + 2), total: now.length };
    });
    button(rowOf(el, 'B'), '解除停權')!.click();
    await settle(fixture);
    button(dialog()!, '解除停權')!.click();
    await settle(fixture);
    expect(
      Array.from(el.querySelectorAll('[data-testid^="user-"]')).map((r) =>
        r.getAttribute('data-testid'),
      ),
    ).toEqual(['user-A', 'user-C']);
    expect(el.textContent).toContain('顯示 2 位，共 3 位。');
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(service.list).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 2 }));
    expect(
      Array.from(el.querySelectorAll('[data-testid^="user-"]')).map((r) =>
        r.getAttribute('data-testid'),
      ),
    ).toEqual(['user-A', 'user-C', 'user-D']);
  });

  it('never lists a user twice if a page overlaps what is already shown', async () => {
    const { el, fixture, service } = await setup([person('u1', 'A'), person('u2', 'B')], 3);
    service.list.mockResolvedValueOnce({ users: [person('u2', 'B'), person('u3', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await settle(fixture);
    expect(el.querySelectorAll('[data-testid^="user-"]')).toHaveLength(3);
  });
});

describe('changeErrorText', () => {
  it('names the self-change refusal and the unreachable server', () => {
    expect(changeErrorText(new ConnectError('x', Code.FailedPrecondition))).toContain('自己');
    expect(changeErrorText(new ConnectError('x', Code.Unavailable))).toBe(
      '連不上伺服器，請再試一次',
    );
  });
});
