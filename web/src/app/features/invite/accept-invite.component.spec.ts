import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../core/auth/auth.service';
import { AccountService } from '../../core/user/account.service';
import { AcceptInviteComponent, INVITE_EXPIRED_TEXT } from './accept-invite.component';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

async function setup(accept: ReturnType<typeof vi.fn>) {
  const refresh = vi.fn().mockResolvedValue(undefined);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountService, useValue: { acceptManagerInvite: accept } },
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
  const el = fixture.nativeElement as HTMLElement;
  const click = async (text: string) => {
    const target = must(
      Array.from(el.querySelectorAll<HTMLElement>('button, a')).find(
        (b) => b.textContent?.trim() === text,
      ),
    );
    target.click();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return { el, click, navigateByUrl, refresh };
}

describe('AcceptInviteComponent', () => {
  it('shows only the question and the two buttons', async () => {
    const { el } = await setup(vi.fn());
    expect(must(el.querySelector('h1')).textContent).toBe('接受這個管理員邀請？');
    expect(Array.from(el.querySelectorAll('button, a')).map((b) => b.textContent?.trim())).toEqual([
      '接受',
      '取消',
    ]);
    expect(el.querySelector('[role="alert"]')).toBeNull();
  });

  it('goes to the group buy settings page after accepting', async () => {
    const accept = vi.fn().mockResolvedValue({ groupBuyId: 'g1', eventId: '' });
    const { click, navigateByUrl, refresh } = await setup(accept);
    await click('接受');
    expect(accept).toHaveBeenCalledWith('tok');
    expect(refresh).toHaveBeenCalled();
    expect(navigateByUrl).toHaveBeenCalledWith('/manage/g/g1/settings');
  });

  it('goes to the event settings page for an event invite', async () => {
    const accept = vi.fn().mockResolvedValue({ groupBuyId: '', eventId: 'e1' });
    const { click, navigateByUrl } = await setup(accept);
    await click('接受');
    expect(navigateByUrl).toHaveBeenCalledWith('/manage/e/e1/settings');
  });

  it.each([Code.FailedPrecondition, Code.NotFound])(
    'says the link is no longer valid on code %s',
    async (code) => {
      const { el, click, navigateByUrl } = await setup(
        vi.fn().mockRejectedValue(new ConnectError('gone', code)),
      );
      await click('接受');
      expect(must(el.querySelector('[role="alert"]')).textContent).toBe(INVITE_EXPIRED_TEXT);
      expect(navigateByUrl).not.toHaveBeenCalled();
    },
  );

  it('shows the shared sentence for other failures', async () => {
    const { el, click } = await setup(
      vi.fn().mockRejectedValue(new ConnectError('down', Code.Unavailable)),
    );
    await click('接受');
    expect(must(el.querySelector('[role="alert"]')).textContent).toBe('連不上伺服器，請再試一次');
  });

  it('cancel links to the home page', async () => {
    const { el } = await setup(vi.fn());
    const cancel = must(
      Array.from(el.querySelectorAll('a')).find((a) => a.textContent?.trim() === '取消'),
    );
    expect(cancel.getAttribute('href')).toBe('/');
  });
});
