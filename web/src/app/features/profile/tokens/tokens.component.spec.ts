import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it, vi } from 'vitest';
import {
  AccessTokenSchema,
  CreateAccessTokenResponseSchema,
  type AccessToken,
} from '../../../core/api/gen/buygo/v1/user_pb';
import { AccountService } from '../../../core/user/account.service';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { TokensComponent } from './tokens.component';

const day = 24 * 60 * 60 * 1000;
const token = (id: string, name: string, extra: Partial<AccessToken> = {}): AccessToken =>
  create(AccessTokenSchema, {
    id,
    name,
    createdAt: timestampFromDate(new Date(Date.now() - day)),
    expiresAt: timestampFromDate(new Date(Date.now() + 30 * day)),
    ...extra,
  });

async function setup(list: AccessToken[] | Error) {
  const account = {
    listAccessTokens: vi.fn(() =>
      list instanceof Error ? Promise.reject(list) : Promise.resolve(list),
    ),
    createAccessToken: vi.fn().mockResolvedValue(
      create(CreateAccessTokenResponseSchema, {
        token: token('t9', '整理商品'),
        plaintext: 'bg_pat_SECRET',
      }),
    ),
    revokeAccessToken: vi.fn(),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AccountService, useValue: account },
      { provide: UiToastService, useValue: toast },
    ],
  });
  const fixture: ComponentFixture<TokensComponent> = TestBed.createComponent(TokensComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, account, toast };
}

describe('TokensComponent', () => {
  it('lists tokens, with revoke only for the ones still valid', async () => {
    const { el } = await setup([
      token('t1', '對帳小工具'),
      token('t2', '舊的測試', { revokedAt: timestampFromDate(new Date(Date.now() - day)) }),
    ]);
    const rows = el.querySelectorAll('.token');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('尚未使用');
    expect(rows[0].querySelector('button')?.textContent).toContain('撤銷');
    expect(rows[1].textContent).toContain('已失效');
    expect(rows[1].querySelector('button')).toBeNull();
  });

  it('links to the API docs, in a new tab', async () => {
    const { el } = await setup([]);
    const docs = el.querySelector<HTMLAnchorElement>('a[href="/docs/api/README.md"]');
    expect(docs?.textContent?.trim()).toBe('看 API 文件');
    expect(docs?.target).toBe('_blank');
    expect(docs?.rel).toBe('noopener');
  });

  it('shows empty and error states', async () => {
    const empty = await setup([]);
    expect(empty.el.textContent).toContain('還沒有權杖');
    TestBed.resetTestingModule();
    const failed = await setup(new Error('x'));
    expect(failed.el.textContent).toContain('讀取失敗');
  });

  it('shows the plaintext once after creating, with the warnings, and copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const { fixture, el, account, toast } = await setup([]);
    vi.stubGlobal('navigator', { userAgent: '', clipboard: { writeText } });
    const name = el.querySelector<HTMLInputElement>('form input')!;
    name.value = '整理商品';
    name.dispatchEvent(new Event('input'));
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await fixture.whenStable();
    fixture.detectChanges();

    expect(account.createAccessToken.mock.calls[0][0]).toBe('整理商品');
    expect(el.querySelector('[data-testid="plaintext"]')?.textContent).toBe('bg_pat_SECRET');
    expect(el.textContent).toContain('離開後就看不到了');
    expect(el.textContent).toContain('請當成密碼保管，不要貼到群組或公開的地方');

    const copy = Array.from(el.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('複製權杖'),
    )!;
    copy.click();
    await Promise.resolve();
    expect(writeText).toHaveBeenCalledWith('bg_pat_SECRET');
    expect(toast.show).toHaveBeenCalledWith('已複製');
    vi.unstubAllGlobals();
  });

  it('does not show a plaintext before anything was created, and rejects an empty name', async () => {
    const { fixture, el, account } = await setup([token('t1', 'a')]);
    expect(el.querySelector('[data-testid="plaintext"]')).toBeNull();
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    fixture.detectChanges();
    expect(account.createAccessToken).not.toHaveBeenCalled();
    expect(el.textContent).toContain('請填寫名稱');
  });
});
