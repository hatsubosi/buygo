import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { MeSchema, type Me } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { AccountService } from '../../../core/user/account.service';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { NotificationSettingsComponent } from './notification-settings.component';

function me(extra: MessageInitShape<typeof MeSchema> = {}): Me {
  return create(MeSchema, {
    email: 'a@example.com',
    emailConfirmed: true,
    notifyActivity: true,
    mailEnabled: true,
    ...extra,
  });
}

async function setup(user: Me) {
  const account = {
    requestEmailConfirmation: vi.fn().mockResolvedValue(undefined),
    updateNotificationSettings: vi.fn().mockResolvedValue(undefined),
  };
  const toast = { show: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      { provide: AuthService, useValue: { user: signal<Me | null>(user) } },
      { provide: AccountService, useValue: account },
      { provide: UiToastService, useValue: toast },
    ],
  });
  const fixture = TestBed.createComponent(NotificationSettingsComponent);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
  const box = (name: string) => el.querySelector<HTMLInputElement>(`[data-switch="${name}"]`)!;
  return { el, account, toast, button, box, settle };
}

describe('NotificationSettingsComponent', () => {
  it('shows a confirmed address with no letter to resend', async () => {
    const { el, button, box } = await setup(me());
    expect(el.textContent).toContain('a@example.com');
    expect(el.textContent).toContain('已確認');
    expect(button('寄確認信')).toBeUndefined();
    expect(button('重寄')).toBeUndefined();
    expect(el.textContent).not.toContain('寄往');
    expect(box('activity').checked).toBe(true);
    expect(box('deadline').checked).toBe(false);
  });

  it('says an address nothing was asked for is not confirmed, and offers 寄確認信', async () => {
    const { el, account, toast, button, settle } = await setup(me({ emailConfirmed: false }));
    expect(el.textContent).toContain('還沒確認');
    expect(el.textContent).toContain('確認後才會開始收到通知信');
    expect(el.textContent).not.toContain('正在寄往');
    expect(button('重寄')).toBeUndefined();
    button('寄確認信')!.click();
    await settle();
    expect(account.requestEmailConfirmation).toHaveBeenCalledWith('');
    expect(toast.show).toHaveBeenCalledWith('確認信寄送中，可能要幾分鐘才會收到');
  });

  it('says a requested letter is on its way to that address, and offers 重寄', async () => {
    const { el, account, button, settle } = await setup(
      me({ emailConfirmed: false, pendingEmail: 'a@example.com' }),
    );
    expect(el.textContent).toContain('確認信正在寄往 a@example.com，可能要幾分鐘才會收到');
    expect(el.textContent).not.toContain('確認後才會開始收到通知信');
    expect(button('寄確認信')).toBeUndefined();
    button('重寄')!.click();
    await settle();
    expect(account.requestEmailConfirmation).toHaveBeenCalledWith('');
  });

  it('names the pending address while the old one still counts', async () => {
    const { el, button } = await setup(me({ pendingEmail: 'new@example.com' }));
    expect(el.textContent).toContain('確認信正在寄往 new@example.com');
    expect(button('重寄')).toBeDefined();
  });

  it('asks for an address before sending, and shows the refusal by the field', async () => {
    const { el, account, button, settle } = await setup(me({ email: '' }));
    expect(el.textContent).toContain('你還沒有信箱');
    button('寄確認信到新信箱')!.click();
    await settle();
    expect(el.textContent).toContain('請輸入信箱');
    expect(account.requestEmailConfirmation).not.toHaveBeenCalled();

    account.requestEmailConfirmation.mockRejectedValue(
      new ConnectError('信箱的格式不對', Code.InvalidArgument),
    );
    const input = el.querySelector<HTMLInputElement>('input[type="email"]')!;
    input.value = ' bad ';
    input.dispatchEvent(new Event('input'));
    button('寄確認信到新信箱')!.click();
    await settle();
    expect(account.requestEmailConfirmation).toHaveBeenCalledWith('bad');
    expect(el.textContent).toContain('信箱的格式不對');
  });

  it('keeps the field for another address folded until asked for, then focuses it', async () => {
    const { el, account, button, settle } = await setup(me());
    const toggle = button('改用另一個信箱')!;
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(el.querySelector('input[type="email"]')).toBeNull();
    expect(button('寄確認信到新信箱')).toBeUndefined();
    expect(el.textContent).not.toContain('點確認信裡的連結後才會換過去');

    document.body.appendChild(el);
    toggle.click();
    await settle();
    const input = el.querySelector<HTMLInputElement>('input[type="email"]')!;
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(input.closest('ui-field')?.textContent).toContain('新的信箱');
    expect(el.textContent).toContain('點確認信裡的連結後才會換過去');
    expect(document.activeElement).toBe(input);

    input.value = 'b@example.com';
    input.dispatchEvent(new Event('input'));
    button('寄確認信到新信箱')!.click();
    await settle();
    expect(account.requestEmailConfirmation).toHaveBeenCalledWith('b@example.com');
    el.remove();
  });

  it('shows the field at once when there is no address', async () => {
    const { el, button } = await setup(me({ email: '' }));
    expect(button('改用另一個信箱')).toBeUndefined();
    expect(el.querySelector('input[type="email"]')).not.toBeNull();
  });

  it('names the group of the two checkboxes', async () => {
    const { el } = await setup(me());
    const group = el.querySelector('[role="group"]')!;
    const name = el.querySelector(`#${group.getAttribute('aria-labelledby')}`);
    expect(name?.textContent?.trim()).toBe('要收哪些信');
    expect(group.querySelectorAll('input[type="checkbox"]')).toHaveLength(2);
  });

  it('saves a switch at once, sending only the one toggled', async () => {
    const { account, box, settle } = await setup(me());
    box('deadline').click();
    await settle();
    expect(account.updateNotificationSettings).toHaveBeenLastCalledWith({ notifyDeadline: true });
    box('activity').click();
    await settle();
    expect(account.updateNotificationSettings).toHaveBeenLastCalledWith({ notifyActivity: false });
  });

  it('puts the switch back when saving fails', async () => {
    const { el, account, box, settle } = await setup(me());
    account.updateNotificationSettings.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    box('activity').click();
    await settle();
    expect(box('activity').checked).toBe(true);
    expect(el.querySelector('[role="alert"]')).not.toBeNull();
  });

  it('does not ask for an address while the letter to one is on its way', async () => {
    const { el } = await setup(
      me({ email: '', emailConfirmed: false, pendingEmail: 'n@example.com' }),
    );
    expect(el.textContent).toContain('確認信正在寄往 n@example.com');
    expect(el.textContent).not.toContain('你還沒有信箱');
  });

  it('does not ask for an address a site without mail cannot take', async () => {
    const { el } = await setup(me({ email: '', emailConfirmed: false, mailEnabled: false }));
    expect(el.textContent).toContain('這個網站沒有開啟寄信');
    expect(el.textContent).not.toContain('你還沒有信箱');
  });

  it('says the site sends no mail, and offers nothing that would', async () => {
    const { el } = await setup(me({ mailEnabled: false, emailConfirmed: false }));
    expect(el.textContent).toContain('這個網站沒有開啟寄信');
    expect(el.querySelectorAll('button, input').length).toBe(0);
  });
});
