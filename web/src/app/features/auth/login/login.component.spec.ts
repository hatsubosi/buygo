import { Location } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { describe, expect, it, vi } from 'vitest';
import { LoginComponent } from './login.component';

async function open(url: string) {
  TestBed.configureTestingModule({
    providers: [provideRouter([{ path: 'login', component: LoginComponent }])],
  });
  const location = TestBed.inject(Location);
  const replace = vi.spyOn(location, 'replaceState');
  await TestBed.inject(Router).navigateByUrl(url);
  const fixture = TestBed.createComponent(LoginComponent);
  fixture.detectChanges();
  return { el: fixture.nativeElement as HTMLElement, replace };
}

describe('LoginComponent', () => {
  it('explains a suspension in a block at the top, then drops the code from the address', async () => {
    const { el, replace } = await open('/login?error=suspended&redirect=%2Fuser');
    const block = el.querySelector('.login-error');
    expect(block?.textContent?.trim()).toBe('這位使用者已被停權，無法登入');
    expect(block?.getAttribute('role')).toBe('alert');
    expect(replace).toHaveBeenCalledWith('/login?redirect=%2Fuser');
  });

  it('shows no block without an error code', async () => {
    const { el, replace } = await open('/login?redirect=%2Fuser');
    expect(el.querySelector('.login-error')).toBeNull();
    expect(replace).not.toHaveBeenCalled();
  });
});
