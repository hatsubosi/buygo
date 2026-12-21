import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { App } from './app';
import { AuthService } from './core/auth/auth.service';

describe('App', () => {
  const loading = signal(true);

  function setup() {
    loading.set(true);
    const boot = document.createElement('div');
    boot.id = 'boot';
    document.body.append(boot);
    TestBed.configureTestingModule({
      imports: [App],
      providers: [
        provideRouter([]),
        { provide: AuthService, useValue: { isLoading: loading.asReadonly() } },
      ],
    });
    const fixture = TestBed.createComponent(App);
    fixture.detectChanges();
    return fixture;
  }

  afterEach(() => document.getElementById('boot')?.remove());

  it('holds the outlet, the toast host and the line at the top', () => {
    const el = setup().nativeElement as HTMLElement;
    expect(el.querySelector('router-outlet')).not.toBeNull();
    expect(el.querySelector('ui-toast-host')).not.toBeNull();
    expect(el.querySelector('app-busy-line')).not.toBeNull();
  });

  it('keeps the boot screen until the first page is in and who is signed in is known', async () => {
    const fixture = setup();
    expect(document.getElementById('boot')).not.toBeNull();
    await TestBed.inject(Router).navigateByUrl('/');
    fixture.detectChanges();
    // The page is in, but the sign-in answer is not: the shell would be empty.
    expect(document.getElementById('boot')).not.toBeNull();
    loading.set(false);
    fixture.detectChanges();
    expect(document.getElementById('boot')).toBeNull();
  });
});
