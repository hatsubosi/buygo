import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ActivatedRouteSnapshot, RouterStateSnapshot } from '@angular/router';
import { of } from 'rxjs';
import { AuthService } from '../../core/auth/auth.service';
import { UiDialog } from '../ui/dialog/dialog.service';
import { askBeforeLeaving, discardUnsavedChanges, warnBeforeUnload } from './unsaved-changes';

function setup(o: { answer?: boolean; signedIn?: boolean; isOpen?: boolean } = {}) {
  const open = vi.fn(() => ({ closed: of(o.answer) }));
  TestBed.configureTestingModule({
    providers: [
      { provide: UiDialog, useValue: { open, isOpen: o.isOpen ?? false } },
      { provide: AuthService, useValue: { isAuthenticated: signal(o.signedIn ?? true) } },
    ],
  });
  const leave = (changed: boolean) =>
    TestBed.runInInjectionContext(() =>
      askBeforeLeaving(
        { hasUnsavedChanges: () => changed },
        {} as ActivatedRouteSnapshot,
        {} as RouterStateSnapshot,
        {} as RouterStateSnapshot,
      ),
    );
  return { open, leave };
}

describe('askBeforeLeaving', () => {
  it('lets a page without changes go', async () => {
    const t = setup();
    expect(await t.leave(false)).toBe(true);
    expect(t.open).not.toHaveBeenCalled();
  });

  it('asks, and leaves only on 離開', async () => {
    const t = setup({ answer: true });
    expect(await t.leave(true)).toBe(true);
    expect(t.open).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({
        data: expect.objectContaining({ title: '還沒儲存，要離開嗎？', action: '離開' }),
      }),
    );
  });

  it('stays on 取消', async () => {
    expect(await setup({ answer: undefined }).leave(true)).toBe(false);
  });

  it('stays without a second dialog when one is already open', async () => {
    const t = setup({ isOpen: true });
    expect(await t.leave(true)).toBe(false);
    expect(t.open).not.toHaveBeenCalled();
  });

  it('does not ask someone who is signed out', async () => {
    const t = setup({ signedIn: false });
    expect(await t.leave(true)).toBe(true);
    expect(t.open).not.toHaveBeenCalled();
  });
});

describe('warnBeforeUnload', () => {
  beforeEach(() => discardUnsavedChanges(false));
  afterEach(() => discardUnsavedChanges(false));

  it("brings up the browser's own question only with changes", () => {
    const prevented = (changed: boolean) => {
      const e = new Event('beforeunload', { cancelable: true });
      warnBeforeUnload({ hasUnsavedChanges: () => changed }, e as BeforeUnloadEvent);
      return e.defaultPrevented;
    };
    expect(prevented(true)).toBe(true);
    expect(prevented(false)).toBe(false);
  });

  it('does not ask while the tab starts again for another user (frontend.md 登入狀態)', () => {
    discardUnsavedChanges(true);
    const e = new Event('beforeunload', { cancelable: true });
    warnBeforeUnload({ hasUnsavedChanges: () => true }, e as BeforeUnloadEvent);
    expect(e.defaultPrevented).toBe(false);
  });
});
