import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { ManagerInviteKind } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { AccountService } from '../../core/user/account.service';
import { AcceptInviteComponent, INVITE_EXPIRED_TEXT } from './accept-invite.component';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

interface Options {
  accept?: ReturnType<typeof vi.fn>;
  get?: ReturnType<typeof vi.fn>;
}

const INVITE = {
  kind: ManagerInviteKind.GROUP_BUY,
  title: '東京代購',
  inviter: { id: 'u1', displayName: '小明', avatarUrl: '' },
};

async function setup({ accept = vi.fn(), get }: Options = {}) {
  const getManagerInvite = get ?? vi.fn().mockResolvedValue(INVITE);
  const refresh = vi.fn().mockResolvedValue(undefined);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountService, useValue: { acceptManagerInvite: accept, getManagerInvite } },
      { provide: AuthService, useValue: { refresh } },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap({ token: 'tok' }) } },
      },
    ],
  });
  const navigateByUrl = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
  const fixture = TestBed.createComponent(AcceptInviteComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const buttons = () =>
    Array.from(el.querySelectorAll('ui-sheet button, ui-sheet a')).map((b) =>
      b.textContent?.trim(),
    );
  const click = async (text: string) => {
    const target = must(
      Array.from(el.querySelectorAll<HTMLElement>('ui-sheet button, ui-sheet a')).find(
        (b) => b.textContent?.trim() === text,
      ),
    );
    target.click();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return { el, click, buttons, getManagerInvite, navigateByUrl, refresh };
}

describe('AcceptInviteComponent', () => {
  it('looks the invite up and says what it is for and who sent it', async () => {
    const { el, buttons, getManagerInvite } = await setup();
    expect(getManagerInvite).toHaveBeenCalledWith('tok');
    expect(must(el.querySelector('h1')).textContent).toBe('接受管理員邀請？');
    expect(el.textContent).toContain('小明 邀請你成為「東京代購」的管理員。');
    expect(el.textContent).toContain(
      '接受後你會成為這個團購的管理員，可以管理商品、訂單與付款，也看得到所有成員的收件資料與付款紀錄。',
    );
    expect(buttons()).toEqual(['接受', '取消']);
    expect(el.querySelector('[role="alert"]')).toBeNull();
  });

  it('starts with a link home, since phones show no bottom navigation here', async () => {
    const { el } = await setup();
    const back = must(el.querySelector<HTMLAnchorElement>('a.back'));
    expect(back.textContent?.trim()).toBe('首頁');
    expect(back.getAttribute('href')).toBe('/');
  });

  it('says 活動 for an event invite', async () => {
    const { el } = await setup({
      get: vi.fn().mockResolvedValue({ ...INVITE, kind: ManagerInviteKind.EVENT, title: '聚餐' }),
    });
    expect(el.textContent).toContain('小明 邀請你成為「聚餐」的管理員。');
    expect(el.textContent).toContain('接受後你會成為這個活動的管理員');
  });

  it('shows a skeleton while the lookup is pending', async () => {
    const { el } = await setup({ get: vi.fn().mockReturnValue(new Promise(() => undefined)) });
    expect(el.querySelector('ui-skeleton')).not.toBeNull();
    expect(el.querySelector('button')).toBeNull();
  });

  it('shows a dead link with only 回首頁 when the lookup says NotFound', async () => {
    const { el, buttons } = await setup({
      get: vi.fn().mockRejectedValue(new ConnectError('gone', Code.NotFound)),
    });
    expect(must(el.querySelector('[role="alert"]')).textContent).toBe(INVITE_EXPIRED_TEXT);
    expect(buttons()).toEqual(['回首頁']);
    expect(must(el.querySelector('a')).getAttribute('href')).toBe('/');
  });

  it('offers a retry when the lookup fails otherwise', async () => {
    const get = vi
      .fn()
      .mockRejectedValueOnce(new ConnectError('down', Code.Unavailable))
      .mockResolvedValue(INVITE);
    const { el, click, buttons } = await setup({ get });
    expect(el.querySelector('ui-load-error')).not.toBeNull();
    expect(buttons()).toEqual(['再試一次']);
    await click('再試一次');
    expect(buttons()).toEqual(['接受', '取消']);
  });

  it('goes to the group buy settings page after accepting', async () => {
    const accept = vi.fn().mockResolvedValue({ groupBuyId: 'g1', eventId: '' });
    const { click, navigateByUrl, refresh } = await setup({ accept });
    await click('接受');
    expect(accept).toHaveBeenCalledWith('tok');
    expect(refresh).toHaveBeenCalled();
    expect(navigateByUrl).toHaveBeenCalledWith('/manage/g/g1/settings');
  });

  it('goes to the event settings page for an event invite', async () => {
    const accept = vi.fn().mockResolvedValue({ groupBuyId: '', eventId: 'e1' });
    const { click, navigateByUrl } = await setup({ accept });
    await click('接受');
    expect(navigateByUrl).toHaveBeenCalledWith('/manage/e/e1/settings');
  });

  it.each([Code.FailedPrecondition, Code.NotFound])(
    'turns into a dead link with only 回首頁 when accepting fails with code %s',
    async (code) => {
      const { el, click, buttons, navigateByUrl } = await setup({
        accept: vi.fn().mockRejectedValue(new ConnectError('gone', code)),
      });
      await click('接受');
      expect(must(el.querySelector('[role="alert"]')).textContent).toBe(INVITE_EXPIRED_TEXT);
      expect(buttons()).toEqual(['回首頁']);
      expect(navigateByUrl).not.toHaveBeenCalled();
    },
  );

  it('shows the shared sentence for other accept failures and keeps the buttons', async () => {
    const { el, click, buttons } = await setup({
      accept: vi.fn().mockRejectedValue(new ConnectError('down', Code.Unavailable)),
    });
    await click('接受');
    expect(must(el.querySelector('[role="alert"]')).textContent).toBe('連不上伺服器，請再試一次');
    expect(buttons()).toEqual(['接受', '取消']);
  });

  it('cancel links to the home page', async () => {
    const { el } = await setup();
    const cancel = must(
      Array.from(el.querySelectorAll('a')).find((a) => a.textContent?.trim() === '取消'),
    );
    expect(cancel.getAttribute('href')).toBe('/');
  });
});
