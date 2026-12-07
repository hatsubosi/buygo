import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';

/** Development showcase only: a pretend RPC that takes a moment and fails. */
const FAKE_RPC_MS = 1200;

@Component({
  selector: 'app-demo-confirm',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, UiDialogCancel, UiButton],
  template: `
    <ui-dialog-frame title="刪除這筆付款紀錄？">
      <p>刪除後無法復原，這筆訂單會回到尚未付款。</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="danger" (click)="ref.close(true)">刪除</button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class DemoConfirmDialog {
  protected readonly ref = inject(UiDialogRef);
}

@Component({
  selector: 'app-demo-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, UiDialogCancel, UiButton, UiField, UiInput],
  template: `
    <ui-dialog-frame title="記錄付款" [error]="error()">
      <ui-field label="金額" hint="整數，單位是新台幣">
        <input uiInput inputmode="numeric" />
      </ui-field>
      <ui-field label="備註" optional>
        <input uiInput />
      </ui-field>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="primary" [submitting]="ref.submitting()" (click)="submit()">
          記錄付款
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class DemoFormDialog {
  protected readonly ref = inject(UiDialogRef);
  protected readonly error = signal('');

  protected submit(): void {
    this.error.set('');
    this.ref.submitting.set(true);
    setTimeout(() => {
      this.ref.submitting.set(false);
      this.error.set('連不上伺服器，請再試一次');
    }, FAKE_RPC_MS);
  }
}

@Component({
  selector: 'app-demo-wide',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, UiDialogCancel, UiButton],
  template: `
    <ui-dialog-frame title="重新計價">
      <p>寬的內容用 960px，例如重新計價的對照表。</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="primary" (click)="ref.close()">套用</button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class DemoWideDialog {
  protected readonly ref = inject(UiDialogRef);
}

@Component({
  selector: 'app-demo-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, UiButton, UiChoice],
  template: `
    <ui-dialog-frame title="取貨方式">
      <ui-choice><input type="radio" name="pickup" checked />店到店</ui-choice>
      <ui-choice><input type="radio" name="pickup" />宅配</ui-choice>
      <ng-container uiDialogFooter>
        <button uiButton="primary" (click)="ref.close()">確定</button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class DemoSheet {
  protected readonly ref = inject(UiDialogRef);
}
