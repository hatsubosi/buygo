import { inject } from '@angular/core';
import type { CanDeactivateFn } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { AuthService } from '../../core/auth/auth.service';
import { UiConfirmDialog, type UiConfirmData } from '../ui/dialog/confirm-dialog';
import { UiDialog } from '../ui/dialog/dialog.service';

/** A page with a long form: says whether the user would lose something by leaving. */
export interface HasUnsavedChanges {
  hasUnsavedChanges(): boolean;
}

/**
 * Asks before leaving a form with unsaved changes (frontend.md「換頁」).
 * Signed out, nothing can be saved any more, so it does not ask. Closing or
 * reloading the tab is the page's own `beforeunload`: see `warnBeforeUnload`.
 */
export const askBeforeLeaving: CanDeactivateFn<HasUnsavedChanges> = async (page) => {
  if (!page?.hasUnsavedChanges() || !inject(AuthService).isAuthenticated()) return true;
  const dialog = inject(UiDialog);
  if (dialog.isOpen) return false;
  const data: UiConfirmData = {
    title: '還沒儲存，要離開嗎？',
    body: '離開的話，剛剛的修改不會保留。',
    action: '離開',
    run: () => Promise.resolve(),
  };
  return (
    (await firstValueFrom(
      dialog.open<UiConfirmDialog, UiConfirmData, boolean>(UiConfirmDialog, { data }).closed,
    )) === true
  );
};

let discarding = false;

/**
 * Set while the tab starts again because another user signed in (frontend.md
 * 登入狀態): what is on the form was typed by the earlier user and may not be
 * kept, so the reload does not ask.
 */
export function discardUnsavedChanges(on: boolean): void {
  discarding = on;
}

/** For `(window:beforeunload)`: the browser shows its own question. */
export function warnBeforeUnload(page: HasUnsavedChanges, event: BeforeUnloadEvent): void {
  if (page.hasUnsavedChanges() && !discarding) event.preventDefault();
}
