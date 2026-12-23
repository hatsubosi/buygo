import { type Type } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { NotificationClass } from '../../core/api/gen/buygo/v1/user_pb';
import { AccountService } from '../../core/user/account.service';
import { CONFIRM_DEAD_TEXT, ConfirmEmailComponent } from './confirm-email.component';
import { OFF_DEAD_TEXT, TurnOffNotificationsComponent } from './turn-off.component';

async function setup(page: Type<unknown>, params: Record<string, string>) {
  const account = {
    confirmEmail: vi.fn().mockResolvedValue(undefined),
    turnOffNotifications: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountService, useValue: account },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap(params) } },
      },
    ],
  });
  const fixture = TestBed.createComponent(page);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const press = async () => {
    el.querySelector('button')!.click();
    await settle();
  };
  return { el, account, press };
}

describe('確認信箱', () => {
  it('confirms only when the button is pressed', async () => {
    const { el, account, press } = await setup(ConfirmEmailComponent, { token: 'tok' });
    expect(account.confirmEmail).not.toHaveBeenCalled();
    await press();
    expect(account.confirmEmail).toHaveBeenCalledWith('tok');
    expect(el.textContent).toContain('信箱已確認');
  });

  it('says a dead or someone else’s link is one', async () => {
    const { el, account, press } = await setup(ConfirmEmailComponent, { token: 'tok' });
    account.confirmEmail.mockRejectedValue(new ConnectError('x', Code.NotFound));
    await press();
    expect(el.textContent).toContain(CONFIRM_DEAD_TEXT);
    expect(el.querySelector('button')).toBeNull();
  });
});

describe('關閉通知信', () => {
  it('switches off the class of the link and says where to switch it back on', async () => {
    const { el, account, press } = await setup(TurnOffNotificationsComponent, {
      token: 'tok',
      class: 'activity',
    });
    expect(account.turnOffNotifications).not.toHaveBeenCalled();
    await press();
    expect(account.turnOffNotifications).toHaveBeenCalledWith('tok', NotificationClass.ACTIVITY);
    expect(el.textContent).toContain('個人頁重新開啟');
  });

  it('names the class as the foot of its letters does', async () => {
    const { el } = await setup(TurnOffNotificationsComponent, { token: 'tok', class: 'activity' });
    expect(el.textContent).toContain('訂單、報名與經營的通知信');
  });

  it('offers nothing for an unknown class', async () => {
    const { el } = await setup(TurnOffNotificationsComponent, { token: 'tok', class: 'x' });
    expect(el.textContent).toContain(OFF_DEAD_TEXT);
    expect(el.querySelector('button')).toBeNull();
  });

  it('keeps the button when the request fails for another reason', async () => {
    const { el, account, press } = await setup(TurnOffNotificationsComponent, {
      token: 'tok',
      class: 'deadline',
    });
    account.turnOffNotifications.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    await press();
    expect(el.querySelector('[role="alert"]')).not.toBeNull();
    expect(el.querySelector('button')).not.toBeNull();
  });
});
