import { Dialog, DialogRef } from '@angular/cdk/dialog';
import { createGlobalPositionStrategy } from '@angular/cdk/overlay';
import { ComponentType } from '@angular/cdk/portal';
import { inject, Injectable, Injector, signal } from '@angular/core';
import { filter, Observable } from 'rxjs';
import { tokenMs } from '../../utils/motion';

/** Desktop widths (frontend.md「對話框」): confirm 480, form 640, wide 960. */
export type UiDialogSize = 'confirm' | 'form' | 'wide';

const WIDTHS: Record<UiDialogSize, string> = {
  confirm: '480px',
  form: '640px',
  wide: '960px',
};

/**
 * Where focus lands on open: the first field; with no field, 「取消」
 * (never the danger button); failing both, the close button, which the frame
 * renders last in the DOM so that it only wins when nothing else matches.
 */
const AUTO_FOCUS = [
  '[data-autofocus]',
  'input:not([type="hidden"]):not([disabled])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[data-dialog-cancel]',
  '[data-dialog-close]',
].join(', ');

let nextTitleId = 0;

export interface UiDialogOptions<D> {
  size?: UiDialogSize;
  /** Bottom sheet: same service, glued to the bottom. Phone widths only. */
  sheet?: boolean;
  /**
   * A dialog with options or a form: a bottom sheet below 768px, a dialog
   * above (frontend.md「對話框」). `sheet` wins when both are given.
   */
  sheetOnPhone?: boolean;
  /** A long form: the whole screen below 768px (「手機上是整頁」), a dialog above. */
  fullOnPhone?: boolean;
  data?: D;
}

/**
 * Handle injected into dialog content. Content sets `submitting` while its RPC
 * runs; the frame marks `dirty` when the user types in it.
 */
export class UiDialogRef<R = unknown> {
  readonly titleId = `ui-dialog-title-${nextTitleId++}`;
  readonly submitting = signal(false);
  readonly dirty = signal(false);
  private cdkRef!: DialogRef<R, unknown>;
  private leaving = false;

  constructor(
    readonly sheet: boolean,
    /** Fills the phone screen (fullOnPhone). */
    readonly full = false,
  ) {}

  get closed(): Observable<R | undefined> {
    return this.cdkRef.closed;
  }

  /** @internal */
  attach(cdkRef: DialogRef<R, unknown>): void {
    this.cdkRef = cdkRef;
    cdkRef.keydownEvents
      .pipe(filter((e) => e.key === 'Escape' && !e.altKey && !e.ctrlKey && !e.metaKey))
      .subscribe((e) => {
        e.preventDefault();
        this.requestClose();
      });
    // A form the user has typed into stays open on a scrim click (no lost input).
    cdkRef.backdropClick.pipe(filter(() => !this.dirty())).subscribe(() => this.requestClose());
  }

  /**
   * Close with a result, e.g. after the RPC succeeded. The dialog first leaves
   * (frontend.md「動作」, the fast one) and `closed` tells afterwards; while it
   * leaves nothing in it can be pressed, so no button acts a second time.
   * With no motion (the device asks for less) it closes at once.
   */
  close(result?: R): void {
    if (this.leaving) return;
    const pane = this.cdkRef.overlayRef.overlayElement;
    const ms = tokenMs(pane, '--t-fast');
    if (ms <= 0) {
      this.cdkRef.close(result);
      return;
    }
    this.leaving = true;
    pane.inert = true;
    pane.classList.add('ui-leaving');
    this.cdkRef.overlayRef.backdropElement?.classList.add('ui-leaving');
    setTimeout(() => this.cdkRef.close(result), ms);
  }

  /** User-initiated close (close button, 取消, Esc, scrim): ignored while submitting. */
  requestClose(): void {
    if (!this.submitting()) this.close();
  }
}

/** Opens dialogs and bottom sheets on top of @angular/cdk/dialog. */
@Injectable({ providedIn: 'root' })
export class UiDialog {
  private readonly dialog = inject(Dialog);
  private readonly injector = inject(Injector);

  get isOpen(): boolean {
    return this.dialog.openDialogs.length > 0;
  }

  open<C, D = unknown, R = unknown>(
    component: ComponentType<C>,
    options: UiDialogOptions<D> = {},
  ): UiDialogRef<R> {
    if (this.isOpen) {
      // One dialog at a time; a second step changes the content of the open one.
      throw new Error('UiDialog: a dialog is already open');
    }
    const sheet = options.sheet ?? (!!options.sheetOnPhone && isPhoneWidth());
    const full = !sheet && !!options.fullOnPhone && isPhoneWidth();
    const ref = new UiDialogRef<R>(sheet, full);
    const cdkRef = this.dialog.open<R, D, C>(component, {
      data: options.data,
      disableClose: true, // Esc and scrim are handled by UiDialogRef
      hasBackdrop: true,
      backdropClass: 'ui-dialog-backdrop',
      panelClass: sheet ? 'ui-sheet-panel' : 'ui-dialog-panel',
      width: sheet || full ? '100%' : WIDTHS[options.size ?? 'confirm'],
      // Phones: 16px each side for dialogs; sheets and full pages span the screen.
      maxWidth: sheet || full ? '100vw' : 'calc(100vw - 32px)',
      maxHeight: full ? '100dvh' : '85vh',
      height: full ? '100dvh' : undefined,
      ariaLabelledBy: ref.titleId,
      autoFocus: AUTO_FOCUS,
      restoreFocus: true,
      positionStrategy: sheet
        ? createGlobalPositionStrategy(this.injector).centerHorizontally().bottom('0')
        : undefined,
      providers: [{ provide: UiDialogRef, useValue: ref }],
    });
    ref.attach(cdkRef as DialogRef<R, unknown>);
    return ref;
  }
}

function isPhoneWidth(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(max-width: 767px)').matches;
}
