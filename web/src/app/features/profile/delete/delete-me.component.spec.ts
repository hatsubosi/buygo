import { ApplicationRef, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import {
  type DeletionBlocker,
  DeletionBlockerKind,
  DeletionBlockerSchema,
  MeSchema,
} from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { AccountService } from '../../../core/user/account.service';
import { DeleteMeComponent } from './delete-me.component';

const blocker = (
  kind: DeletionBlockerKind,
  at: { title?: string; groupBuyId?: string; eventId?: string } = {},
): DeletionBlocker => create(DeletionBlockerSchema, { kind, title: '某個標題', ...at });

async function setup(...answers: (DeletionBlocker[] | Error)[]) {
  const account = {
    getMyDeletionBlockers: vi.fn(),
    deleteMe: vi.fn().mockResolvedValue(undefined),
  };
  for (const a of answers) {
    if (a instanceof Error) account.getMyDeletionBlockers.mockRejectedValueOnce(a);
    else account.getMyDeletionBlockers.mockResolvedValueOnce(a);
  }
  const auth = {
    user: signal(create(MeSchema, { id: 'u1', displayName: '小安' })),
    contactUrl: signal('https://forms.example/a'),
    leaveDeleted: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountService, useValue: account },
      { provide: AuthService, useValue: auth },
    ],
  });
  const fixture = TestBed.createComponent(DeleteMeComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const type = async (name: string) => {
    const input = el.querySelector('input')!;
    input.value = name;
    input.dispatchEvent(new Event('input'));
    await settle();
  };
  const submit = async () => {
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await settle();
  };
  const button = () => el.querySelector<HTMLButtonElement>('button[type="submit"]');
  return { el, account, auth, type, submit, button, settle };
}

describe('DeleteMeComponent', () => {
  it('lists every kind of blocker with where to settle it, and offers no way to delete', async () => {
    const { el, button } = await setup([
      blocker(DeletionBlockerKind.SYSADMIN, { title: '' }),
      blocker(DeletionBlockerKind.ORDER_NOT_RECEIVED, { groupBuyId: 'g1' }),
      blocker(DeletionBlockerKind.ORDER_NOT_PAID, { groupBuyId: 'g1' }),
      blocker(DeletionBlockerKind.REGISTRATION_NOT_ENDED, { eventId: 'e1' }),
      blocker(DeletionBlockerKind.GROUP_BUY_NOT_ARCHIVED, { groupBuyId: 'g2' }),
      blocker(DeletionBlockerKind.EVENT_NOT_ARCHIVED, { eventId: 'e2' }),
    ]);
    const rows = [...el.querySelectorAll('.blocker')];
    expect(rows.map((r) => r.querySelector('a')?.getAttribute('href') ?? null)).toEqual([
      null,
      '/g/g1/order',
      '/g/g1/order',
      '/e/e1',
      '/manage/g/g2',
      '/manage/e/e2',
    ]);
    expect(rows[0].textContent).toContain('另一位系統管理員');
    expect(rows[2].textContent).toContain('還沒付清');
    expect(button()).toBeNull();
    expect(el.querySelector('a[href="https://forms.example/a"]')).not.toBeNull();
  });

  it("says why a bundle's owner cannot delete themselves yet (BD-51)", async () => {
    const { el, button } = await setup([
      blocker(DeletionBlockerKind.BUNDLE_OWNER, { groupBuyId: 'g3' }),
    ]);
    const row = el.querySelector('.blocker');
    expect(row?.textContent).toContain('你是一套套組的主人。請先取消那一套，或請主辦人換主人。');
    expect(row?.querySelector('a')?.getAttribute('href')).toBe('/g/g3/order');
    expect(button()).toBeNull();
  });

  it('says what a restore from a backup does, and the one case where the person must delete again', async () => {
    const { el } = await setup([]);
    const text = el.textContent ?? '';
    expect(text).toContain('刪除後立刻生效，無法復原');
    expect(text).toContain('只有網站壞了要從備份還原時，資料會暫時回來，我們會再刪除一次');
    expect(text).toContain('我們無從得知最後一次備份之後有誰刪除過');
    expect(text).toContain('資料會留著，要請你登入後再刪除一次');
  });

  it('says the rejection reasons are cleared and the adjustment descriptions stay', async () => {
    const { el } = await setup([]);
    const text = el.textContent ?? '';
    expect(text).toContain('帳號後五碼與付款被退回時寫給你的退回原因');
    expect(text).toContain('加減項說明也跟著金額留著');
  });

  it('tells a person who manages something that the covers and product photos they uploaded stay', async () => {
    const { el, auth } = await setup([]);
    expect(el.textContent).not.toContain('你上傳的封面圖、商品圖與規格圖');
    auth.user.set(create(MeSchema, { id: 'u1', displayName: '小安', managesAnything: true }));
    TestBed.inject(ApplicationRef).tick();
    expect(el.textContent).toContain('你上傳的封面圖、商品圖與規格圖是團購與活動的內容，也會留著');
  });

  it('deletes only once the own name is typed, then leaves', async () => {
    const { account, auth, type, submit, button } = await setup([]);
    expect(button()?.disabled).toBe(true);
    for (const wrong of ['小', '小安安']) {
      await type(wrong);
      expect(button()?.disabled).toBe(true);
      await submit();
    }
    expect(account.deleteMe).not.toHaveBeenCalled();

    await type(' 小安 ');
    expect(button()?.disabled).toBe(false);
    await submit();
    expect(account.deleteMe).toHaveBeenCalledExactlyOnceWith('小安');
    expect(auth.leaveDeleted).toHaveBeenCalledTimes(1);
  });

  it('shows what came up meanwhile when the server refuses', async () => {
    const { el, account, auth, type, submit, button, settle } = await setup(
      [],
      [blocker(DeletionBlockerKind.ORDER_NOT_RECEIVED, { groupBuyId: 'g1' })],
    );
    account.deleteMe.mockRejectedValue(new ConnectError('x', Code.FailedPrecondition));
    await type('小安');
    await submit();
    await settle(); // the list is read again after the refusal
    expect(el.textContent).toContain('還有商品沒取貨');
    expect(button()).toBeNull();
    expect(auth.leaveDeleted).not.toHaveBeenCalled();
  });

  it('keeps the form with a reason when deleting fails', async () => {
    const { el, account, auth, type, submit, button } = await setup([]);
    account.deleteMe.mockRejectedValue(new ConnectError('x', Code.Aborted));
    await type('小安');
    await submit();
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('剛好有變動');
    expect(button()?.disabled).toBe(false);
    expect(auth.leaveDeleted).not.toHaveBeenCalled();
  });

  it('offers a retry when the blockers cannot be read', async () => {
    const { el, button, settle } = await setup(new Error('offline'), []);
    expect(button()).toBeNull();
    el.querySelector<HTMLButtonElement>('ui-load-error button')!.click();
    await settle();
    expect(button()).not.toBeNull();
  });
});
