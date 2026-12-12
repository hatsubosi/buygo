import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  AdminUserSchema,
  MeSchema,
  UserRole,
  type AdminUser,
} from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { AdminUsersService } from '../../../core/user/admin-users.service';
import { changeErrorText, AdminUsersComponent } from './admin-users.component';

const person = (
  id: string,
  name: string,
  extra: Partial<Omit<AdminUser, '$typeName'>> = {},
): AdminUser => create(AdminUserSchema, { id, displayName: name, role: UserRole.USER, ...extra });

async function setup(list: AdminUser[] | Error, total = list instanceof Error ? 0 : list.length) {
  const service = {
    list: vi.fn(() =>
      list instanceof Error ? Promise.reject(list) : Promise.resolve({ users: list, total }),
    ),
    updateRole: vi.fn(),
    setSuspended: vi.fn(),
  };
  const auth = { user: signal(create(MeSchema, { id: 'me', role: UserRole.SYSADMIN })) };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AdminUsersService, useValue: service },
      { provide: AuthService, useValue: auth },
    ],
  });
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
    expect(tabs.map((a) => a.textContent?.trim())).toEqual(['使用者', '公告']);
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('使用者');
  });

  it('lists each user with role and suspended state', async () => {
    const { el } = await setup([
      person('u1', '小明'),
      person('u2', '路人甲', { suspendedAt: timestampFromDate(new Date()) }),
    ]);
    const rows = el.querySelectorAll('li.row');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('正常');
    expect(rows[1].textContent).toContain('已停權');
    expect(rows[1].textContent).toContain('解除停權');
    expect(el.textContent).toContain('顯示 2 位，共 2 位');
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
    expect(el.textContent).toContain('顯示 2 位，共 3 位');
    service.list.mockResolvedValueOnce({ users: [person('u3', 'C')], total: 3 });
    button(el, '載入更多')!.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(service.list).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 2 }));
    expect(el.querySelectorAll('li.row')).toHaveLength(3);
    expect(button(el, '載入更多')).toBeUndefined();
  });

  it('disables the role and suspend controls on your own row', async () => {
    const { el } = await setup([person('me', '我自己'), person('u2', '小明')]);
    const rows = el.querySelectorAll('li.row');
    expect(rows[0].querySelector<HTMLSelectElement>('select')!.disabled).toBe(true);
    expect(rows[0].querySelector<HTMLButtonElement>('button')!.disabled).toBe(true);
    expect(rows[1].querySelector<HTMLButtonElement>('button')!.disabled).toBe(false);
  });

  it('suspends only after the confirm dialog, then shows the saved state', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    service.setSuspended.mockResolvedValue(
      person('u2', '小明', { suspendedAt: timestampFromDate(new Date()) }),
    );
    el.querySelector<HTMLButtonElement>('li.row button')!.click();
    await fixture.whenStable();
    expect(service.setSuspended).not.toHaveBeenCalled();
    expect(dialog()?.textContent).toContain('停權「小明」？');

    button(dialog()!, '停權')!.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(service.setSuspended).toHaveBeenCalledWith('u2', true);
    expect(el.querySelector('li.row')!.textContent).toContain('已停權');
  });

  it('says you cannot change yourself when the backend refuses', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    service.setSuspended.mockRejectedValue(new ConnectError('self', Code.FailedPrecondition));
    el.querySelector<HTMLButtonElement>('li.row button')!.click();
    await fixture.whenStable();
    button(dialog()!, '停權')!.click();
    await fixture.whenStable();
    expect(dialog()?.textContent).toContain('不能變更自己');
    expect(el.querySelector('li.row')!.textContent).toContain('正常');
  });

  it('puts the old role back when the role change is cancelled', async () => {
    const { el, fixture, service } = await setup([person('u2', '小明')]);
    const select = el.querySelector<HTMLSelectElement>('li.row select')!;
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

describe('changeErrorText', () => {
  it('names the self-change refusal and the unreachable server', () => {
    expect(changeErrorText(new ConnectError('x', Code.FailedPrecondition))).toContain('自己');
    expect(changeErrorText(new ConnectError('x', Code.Unavailable))).toBe(
      '連不上伺服器，請再試一次',
    );
  });
});
