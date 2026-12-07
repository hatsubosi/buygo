import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { Location } from '@angular/common';
import { Component } from '@angular/core';
import { authErrorMessage, takeAuthError, UNKNOWN_AUTH_ERROR } from './auth-error';

describe('authErrorMessage', () => {
  const codes = [
    'state_invalid',
    'provider_denied',
    'provider_error',
    'link_session_mismatch',
    'identity_taken',
    'provider_already_linked',
    'suspended',
  ];

  it('has its own sentence for each of the seven A-13 codes', () => {
    const sentences = codes.map(authErrorMessage);
    expect(new Set(sentences).size).toBe(7);
    expect(sentences).not.toContain(UNKNOWN_AUTH_ERROR);
    expect(authErrorMessage('suspended')).toBe('這位使用者已被停權，無法登入');
  });

  it('falls back to the generic sentence for anything else', () => {
    expect(authErrorMessage('nope')).toBe('登入失敗，請再試一次');
    expect(authErrorMessage('')).toBe('登入失敗，請再試一次');
    expect(authErrorMessage('toString')).toBe('登入失敗，請再試一次');
  });
});

describe('takeAuthError', () => {
  function setup(query: Record<string, string>): string | null {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: ActivatedRoute,
          useValue: { snapshot: { queryParamMap: convertToParamMap(query) } },
        },
      ],
    });
    return TestBed.runInInjectionContext(() => takeAuthError());
  }

  it('returns the sentence and takes the code out of the address, keeping other parameters', () => {
    const location = { replaceState: vi.fn() };
    TestBed.overrideProvider(Location, { useValue: location });
    expect(setup({ error: 'identity_taken' })).toBe(authErrorMessage('identity_taken'));
    expect(location.replaceState).toHaveBeenCalledTimes(1);
  });

  it('does nothing without an error parameter', () => {
    const location = { replaceState: vi.fn() };
    TestBed.overrideProvider(Location, { useValue: location });
    expect(setup({})).toBeNull();
    expect(location.replaceState).not.toHaveBeenCalled();
  });
});

@Component({ template: '' })
class Page {
  readonly error = takeAuthError();
}

describe('takeAuthError on a real route', () => {
  it('drops only the error code from the address and keeps redirect', async () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([{ path: 'login', component: Page }])],
    });
    const replace = vi.spyOn(TestBed.inject(Location), 'replaceState');
    await TestBed.inject(Router).navigateByUrl('/login?error=suspended&redirect=%2Fuser');
    const fixture = TestBed.createComponent(Page);
    expect(fixture.componentInstance.error).toBe('這位使用者已被停權，無法登入');
    expect(replace).toHaveBeenCalledWith('/login?redirect=%2Fuser');
  });
});
