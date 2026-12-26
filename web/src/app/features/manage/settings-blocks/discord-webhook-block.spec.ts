import { TestBed } from '@angular/core/testing';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { DiscordWebhookBlockComponent } from './discord-webhook-block';

const URL = 'https://discord.com/api/webhooks/1/abc';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function setup(inputs: { set?: boolean; failed?: boolean; signedInOnly?: boolean } = {}) {
  const save = vi.fn().mockResolvedValue(undefined);
  const test = vi.fn().mockResolvedValue({ discordWebhookFailed: false });
  const fixture = TestBed.createComponent(DiscordWebhookBlockComponent);
  const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
  const changed = vi.fn();
  fixture.componentInstance.changed.subscribe(changed);
  fixture.componentRef.setInput('set', inputs.set ?? false);
  fixture.componentRef.setInput('failed', inputs.failed ?? false);
  fixture.componentRef.setInput('signedInOnly', inputs.signedInOnly ?? false);
  fixture.componentRef.setInput('save', save);
  fixture.componentRef.setInput('test', test);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const input = () => must(el.querySelector<HTMLInputElement>('input'));
  const button = (name: string) =>
    Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === name);
  const type = (value: string) => {
    input().value = value;
    input().dispatchEvent(new Event('input'));
  };
  const settle = async () => {
    await fixture.whenStable();
    fixture.detectChanges();
  };
  const text = () => el.textContent ?? '';
  return { el, input, button, type, settle, text, save, test, toast, changed };
}

describe('DiscordWebhookBlockComponent (NT-25)', () => {
  it('says nothing is set, with an empty field and nothing to clear', () => {
    const t = setup();
    expect(t.text()).toContain('還沒設定');
    expect(t.input().value).toBe('');
    expect(t.button('清除')).toBeUndefined();
  });

  it('says 已設定 without ever showing the address', () => {
    const t = setup({ set: true });
    expect(t.text()).toContain('已設定');
    expect(t.input().value).toBe('');
    expect(t.button('清除')).toBeDefined();
  });

  it('asks for the address again when posting to it failed', () => {
    const t = setup({ set: true, failed: true });
    expect(t.text()).toContain('發不出去，請重新貼上網址（不支援論壇頻道）');
    const alert = t.el.querySelector('ui-alert[data-testid="webhook-state"]');
    expect(alert?.getAttribute('role')).toBe('alert');
    expect(alert?.textContent?.trim()).toBe('發不出去，請重新貼上網址（不支援論壇頻道）');
    expect(t.text()).not.toContain('已設定');
    expect(t.button('清除')).toBeDefined();
  });

  it('warns that the channel sees the name and link of one only the signed in see', () => {
    const warning = '只有登入的人看得到，但頻道裡的人仍會看到名稱和連結';
    expect(setup({ signedInOnly: true }).text()).toContain(warning);
    expect(setup().text()).not.toContain(warning);
  });

  it('saves what was pasted, trimmed, empties the field and asks to be read again', async () => {
    const t = setup();
    t.type(`  ${URL}  `);
    must(t.button('儲存網址')).click();
    await t.settle();
    expect(t.save).toHaveBeenCalledWith(URL);
    expect(t.input().value).toBe('');
    expect(t.changed).toHaveBeenCalledTimes(1);
  });

  it('does not save an empty field, which would clear the address', async () => {
    const t = setup({ set: true });
    t.type('   ');
    must(t.button('儲存網址')).click();
    await t.settle();
    expect(t.save).not.toHaveBeenCalled();
  });

  it('saves on Enter without submitting the page around it', async () => {
    const t = setup();
    t.type(URL);
    const enter = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true });
    t.input().dispatchEvent(enter);
    await t.settle();
    expect(enter.defaultPrevented).toBe(true);
    expect(t.save).toHaveBeenCalledWith(URL);
  });

  it('clears by saving nothing', async () => {
    const t = setup({ set: true });
    must(t.button('清除')).click();
    await t.settle();
    expect(t.save).toHaveBeenCalledWith('');
    expect(t.changed).toHaveBeenCalledTimes(1);
  });

  it('shows the server’s reason and keeps what was typed', async () => {
    const t = setup();
    t.save.mockRejectedValue(new ConnectError('這不是 Discord 的網址', Code.InvalidArgument));
    t.type('https://example.com');
    must(t.button('儲存網址')).click();
    await t.settle();
    expect(t.el.querySelector('[role="alert"]')?.textContent).toContain('這不是 Discord 的網址');
    expect(t.input().value).toBe('https://example.com');
    expect(t.changed).not.toHaveBeenCalled();
  });
});

describe('DiscordWebhookBlockComponent test message (NT-32)', () => {
  const NAME = '試發一則';

  it('offers it only for a stored address that works', () => {
    expect(setup().button(NAME)).toBeUndefined();
    TestBed.resetTestingModule();
    expect(setup({ set: true, failed: true }).button(NAME)).toBeUndefined();
    TestBed.resetTestingModule();
    const t = setup({ set: true });
    const names = Array.from(t.el.querySelectorAll('button')).map((b) => b.textContent?.trim());
    expect(names).toEqual(['儲存網址', NAME, '清除']);
  });

  it('sends once, says it went to the channel and asks to be read again', async () => {
    const t = setup({ set: true });
    must(t.button(NAME)).click();
    await t.settle();
    expect(t.test).toHaveBeenCalledTimes(1);
    expect(t.save).not.toHaveBeenCalled();
    expect(t.toast).toHaveBeenCalledWith('已發到頻道');
    expect(t.changed).toHaveBeenCalledTimes(1);
  });

  it('claims no success when the address turned out not to work', async () => {
    const t = setup({ set: true });
    t.test.mockResolvedValue({ discordWebhookFailed: true });
    must(t.button(NAME)).click();
    await t.settle();
    expect(t.toast).not.toHaveBeenCalled();
    expect(t.changed).toHaveBeenCalledTimes(1);
  });

  it.each([
    Code.InvalidArgument,
    Code.FailedPrecondition,
    Code.ResourceExhausted,
    Code.Unavailable,
  ])('shows the server’s reason for code %s', async (code) => {
    const t = setup({ set: true });
    t.test.mockRejectedValue(new ConnectError('剛試發過，請過幾秒再試', code));
    must(t.button(NAME)).click();
    await t.settle();
    expect(t.el.querySelector('[role="alert"]')?.textContent?.trim()).toBe(
      '剛試發過，請過幾秒再試',
    );
    expect(t.toast).not.toHaveBeenCalled();
    expect(t.changed).not.toHaveBeenCalled();
  });

  it('shows the shared sentence when a proxy answers for the server', async () => {
    const t = setup({ set: true });
    t.test.mockRejectedValue(new ConnectError('HTTP 502', Code.Unavailable));
    must(t.button(NAME)).click();
    await t.settle();
    expect(t.el.querySelector('[role="alert"]')?.textContent?.trim()).toBe(
      '連不上伺服器，請再試一次',
    );
  });

  it('disables all three buttons while it is on its way', async () => {
    const t = setup({ set: true });
    let done: (v: { discordWebhookFailed: boolean }) => void = () => undefined;
    t.test.mockReturnValue(new Promise((resolve) => (done = resolve)));
    const disabled = () => Array.from(t.el.querySelectorAll('button')).map((b) => b.disabled);
    must(t.button(NAME)).click();
    await t.settle();
    expect(disabled()).toEqual([true, true, true]);
    done({ discordWebhookFailed: false });
    await t.settle();
    await t.settle();
    expect(disabled()).toEqual([false, false, false]);
  });
});
