import { Component, inject, type Type } from '@angular/core';
import { Dialog } from '@angular/cdk/dialog';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { UiButton } from '../button/button';
import { UiField, UiInput } from '../field/field';
import { UiDialogCancel, UiDialogFrame } from './dialog-frame';
import { UiDialog, UiDialogRef } from './dialog.service';

@Component({
  imports: [UiDialogFrame, UiDialogCancel, UiButton],
  template: `
    <ui-dialog-frame title="刪除這筆付款紀錄？">
      <p>刪除後無法復原。</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="danger" class="danger" (click)="ref.close('deleted')">刪除</button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
class ConfirmContent {
  readonly ref = inject(UiDialogRef);
}

@Component({
  imports: [UiDialogFrame, UiDialogCancel, UiButton, UiField, UiInput],
  template: `
    <ui-dialog-frame title="記錄付款">
      <ui-field label="金額"><input uiInput class="amount" /></ui-field>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="primary">記錄付款</button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
class FormContent {
  readonly ref = inject(UiDialogRef);
}

@Component({
  template: `<button class="opener" type="button">開啟</button>`,
})
class Opener {}

describe('UiDialog', () => {
  let fixture: ComponentFixture<Opener>;
  let dialogs: UiDialog;
  let opener: HTMLButtonElement;

  const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;
  const pane = () => overlay().querySelector<HTMLElement>('.ui-dialog');
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  const pressEscape = () =>
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  const clickBackdrop = () =>
    overlay().querySelector<HTMLElement>('.cdk-overlay-backdrop')!.click();

  beforeEach(async () => {
    fixture = TestBed.createComponent(Opener);
    fixture.autoDetectChanges();
    dialogs = TestBed.inject(UiDialog);
    opener = fixture.nativeElement.querySelector('.opener');
    opener.focus();
    await settle();
  });

  afterEach(async () => {
    // Close anything a failing test left open, so the next test starts clean.
    TestBed.inject(Dialog).closeAll();
    await settle();
  });

  async function open<C>(component: Type<C>) {
    const ref = dialogs.open(component, { size: 'confirm' });
    await settle();
    return ref;
  }

  it('labels the dialog by its title and puts focus on 取消 when there is no field', async () => {
    await open(ConfirmContent);
    const container = overlay().querySelector('[role="dialog"]')!;
    const title = pane()!.querySelector('h3')!;
    expect(container.getAttribute('aria-labelledby')).toBe(title.id);
    expect(document.activeElement?.textContent?.trim()).toBe('取消');
  });

  it('closes on Esc and returns focus to the opener', async () => {
    const ref = await open(ConfirmContent);
    const closed = vi.fn();
    ref.closed.subscribe(closed);
    expect(document.activeElement).not.toBe(opener);

    pressEscape();
    await settle();

    expect(pane()).toBeNull();
    expect(closed).toHaveBeenCalledWith(undefined);
    expect(document.activeElement).toBe(opener);
  });

  it('closes on a scrim click when nothing was typed', async () => {
    await open(ConfirmContent);
    clickBackdrop();
    await settle();
    expect(pane()).toBeNull();
  });

  it('closes with the close button and with 取消', async () => {
    await open(ConfirmContent);
    pane()!.querySelector<HTMLButtonElement>('[aria-label="關閉"]')!.click();
    await settle();
    expect(pane()).toBeNull();

    await open(ConfirmContent);
    pane()!.querySelector<HTMLButtonElement>('[data-dialog-cancel]')!.click();
    await settle();
    expect(pane()).toBeNull();
  });

  it('passes a result to whoever opened it', async () => {
    const ref = await open(ConfirmContent);
    const closed = vi.fn();
    ref.closed.subscribe(closed);
    pane()!.querySelector<HTMLButtonElement>('.danger')!.click();
    await settle();
    expect(closed).toHaveBeenCalledWith('deleted');
  });

  describe('with motion (the fast time is 120ms)', () => {
    beforeEach(() => document.documentElement.style.setProperty('--t-fast', '120ms'));
    afterEach(() => {
      vi.useRealTimers();
      document.documentElement.style.removeProperty('--t-fast');
    });

    it('leaves first, with nothing in it pressable, then closes and tells', async () => {
      const ref = await open(ConfirmContent);
      const closed = vi.fn();
      ref.closed.subscribe(closed);
      vi.useFakeTimers();
      const cdkPane = overlay().querySelector('.ui-dialog-panel') as HTMLElement;
      pane()?.querySelector<HTMLButtonElement>('.danger')?.click();
      expect(cdkPane.classList).toContain('ui-leaving');
      expect(cdkPane.inert).toBe(true);
      expect(overlay().querySelector('.cdk-overlay-backdrop')?.classList).toContain('ui-leaving');
      expect(closed).not.toHaveBeenCalled();
      // A second close while it leaves (Esc, another press) changes nothing.
      pressEscape();
      ref.close('again');
      vi.advanceTimersByTime(119);
      expect(pane()).not.toBeNull();
      expect(dialogs.isOpen).toBe(true);
      vi.advanceTimersByTime(1);
      expect(pane()).toBeNull();
      expect(closed).toHaveBeenCalledTimes(1);
      expect(closed).toHaveBeenCalledWith('deleted');
      expect(dialogs.isOpen).toBe(false);
    });
  });

  it('puts focus on the first field of a form', async () => {
    await open(FormContent);
    expect(document.activeElement).toBe(pane()!.querySelector('input.amount'));
  });

  it('keeps a form the user typed into open on a scrim click, but Esc still closes it', async () => {
    await open(FormContent);
    const input = pane()!.querySelector<HTMLInputElement>('input.amount')!;
    input.value = '500';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();

    clickBackdrop();
    await settle();
    expect(pane()).not.toBeNull();
    expect(input.value).toBe('500');

    pressEscape();
    await settle();
    expect(pane()).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  it('cannot be closed while submitting', async () => {
    const ref = await open(FormContent);
    ref.submitting.set(true);
    await settle();

    pressEscape();
    clickBackdrop();
    pane()!.querySelector<HTMLButtonElement>('[data-dialog-cancel]')!.click();
    await settle();
    expect(pane()).not.toBeNull();
    expect(pane()!.querySelector<HTMLButtonElement>('[aria-label="關閉"]')!.disabled).toBe(true);

    ref.submitting.set(false);
    ref.close();
    await settle();
    expect(pane()).toBeNull();
  });

  it('allows one dialog at a time', async () => {
    await open(ConfirmContent);
    expect(() => dialogs.open(FormContent)).toThrow();
  });

  it('opens a bottom sheet with the handle', async () => {
    dialogs.open(ConfirmContent, { sheet: true });
    await settle();
    expect(pane()!.classList).toContain('ui-dialog--sheet');
    expect(pane()!.querySelector('.ui-dialog__handle')).not.toBeNull();
    expect(overlay().querySelector('.ui-sheet-panel')).not.toBeNull();
  });

  for (const [phone, sheet] of [
    [true, true],
    [false, false],
  ]) {
    it(`sheetOnPhone opens ${sheet ? 'a sheet' : 'a dialog'} when the width ${phone ? 'is' : 'is not'} a phone's`, async () => {
      vi.stubGlobal('matchMedia', (q: string) => ({
        matches: phone && q === '(max-width: 767px)',
      }));
      try {
        dialogs.open(ConfirmContent, { sheetOnPhone: true });
        await settle();
        expect(pane()?.classList.contains('ui-dialog--sheet')).toBe(sheet);
      } finally {
        vi.unstubAllGlobals();
      }
    });
  }

  it('fullOnPhone fills a phone screen and stays a dialog on a wide one', async () => {
    for (const phone of [true, false]) {
      vi.stubGlobal('matchMedia', (q: string) => ({
        matches: phone && q === '(max-width: 767px)',
      }));
      try {
        const ref = dialogs.open(ConfirmContent, { fullOnPhone: true });
        await settle();
        expect(pane()?.classList.contains('ui-dialog--full')).toBe(phone);
        ref.close();
        await settle();
      } finally {
        vi.unstubAllGlobals();
      }
    }
  });
});
