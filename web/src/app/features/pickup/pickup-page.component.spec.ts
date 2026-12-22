import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { PICKUP_NOT_FOUND_TEXT, PickupPageComponent } from './pickup-page.component';

async function setup(orderByPickupCode: ReturnType<typeof vi.fn>, managesAnything = true) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: { orderByPickupCode } },
      { provide: AuthService, useValue: { user: () => ({ managesAnything }) } },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap({ code: 'code-9' }) } },
      },
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(PickupPageComponent);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { el: fixture.nativeElement as HTMLElement, navigate, settle };
}

describe('PickupPageComponent', () => {
  it('goes to the deliver page of the order the code belongs to, in place of itself', async () => {
    const lookup = vi.fn().mockResolvedValue({ groupBuyId: 'g1', orderId: 'o1' });
    const t = await setup(lookup);
    expect(lookup).toHaveBeenCalledExactlyOnceWith('code-9');
    expect(t.navigate).toHaveBeenCalledExactlyOnceWith(
      ['/manage/g', 'g1', 'orders', 'o1', 'deliver'],
      { replaceUrl: true },
    );
    expect(t.el.querySelector('ui-not-found')).toBeNull();
    expect(t.el.querySelector('ui-load-error')).toBeNull();
  });

  it('says it found nothing on NotFound, with the way back, and goes nowhere', async () => {
    const t = await setup(vi.fn().mockRejectedValue(new ConnectError('x', Code.NotFound)));
    expect(PICKUP_NOT_FOUND_TEXT).toBe('找不到這筆訂單，或你不是這個團購的主辦人或管理員');
    expect(t.el.querySelector('ui-not-found')?.textContent).toContain(PICKUP_NOT_FOUND_TEXT);
    const back = t.el.querySelector('ui-page-header a');
    expect(back?.textContent).toContain('我經營的');
    expect(back?.getAttribute('href')).toBe('/manage');
    expect(t.el.querySelector('ui-load-error')).toBeNull();
    expect(t.navigate).not.toHaveBeenCalled();
  });

  it('leads someone who manages nothing to 首頁 instead', async () => {
    const t = await setup(vi.fn().mockRejectedValue(new ConnectError('x', Code.NotFound)), false);
    const back = t.el.querySelector('ui-page-header a');
    expect(back?.textContent).toContain('首頁');
    expect(back?.textContent).not.toContain('我經營的');
    expect(back?.getAttribute('href')).toBe('/');
  });

  it('offers to read again on any other failure', async () => {
    const lookup = vi
      .fn()
      .mockRejectedValueOnce(new ConnectError('x', Code.Unavailable))
      .mockResolvedValue({ groupBuyId: 'g1', orderId: 'o1' });
    const t = await setup(lookup);
    expect(t.el.querySelector('ui-not-found')).toBeNull();
    expect(t.navigate).not.toHaveBeenCalled();
    t.el.querySelector<HTMLButtonElement>('ui-load-error button')?.click();
    await t.settle();
    expect(lookup).toHaveBeenCalledTimes(2);
    expect(t.navigate).toHaveBeenCalledTimes(1);
  });
});
