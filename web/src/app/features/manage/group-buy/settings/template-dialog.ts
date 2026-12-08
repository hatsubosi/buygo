import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import type { RateRoundingTemplate } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { ROUNDING_DIGITS, ROUNDING_METHODS } from './settings-form';

export interface TemplateDialogData {
  load: () => Promise<RateRoundingTemplate[]>;
}

/** 套用匯率進位模板: pick one; it closes with the template, and the page fills the fields. */
@Component({
  selector: 'app-template-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiChoice, UiDialogCancel, UiDialogFrame, UiSkeleton],
  template: `
    <ui-dialog-frame title="套用匯率進位模板" [error]="error()">
      @if (templates(); as list) {
        @if (list.length === 0) {
          <p>還沒有匯率進位模板。</p>
        } @else {
          <div role="radiogroup" aria-label="模板">
            @for (t of list; track t.id) {
              <ui-choice
                ><input
                  type="radio"
                  name="template"
                  [checked]="chosen()?.id === t.id"
                  (change)="chosen.set(t)"
                /><span
                  ><strong>{{ t.name }}</strong
                  ><br /><small>{{ describe(t) }}</small></span
                ></ui-choice
              >
            }
          </div>
        }
      } @else if (!error()) {
        <ui-skeleton [rows]="2" />
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        @if (error()) {
          <button uiButton="primary" type="button" (click)="load()">再試一次</button>
        } @else {
          <button uiButton="primary" type="button" [disabled]="!chosen()" (click)="apply()">
            套用
          </button>
        }
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    small {
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class TemplateDialogComponent implements OnInit {
  private readonly ref = inject<UiDialogRef<RateRoundingTemplate>>(UiDialogRef);
  private readonly data = inject<TemplateDialogData>(DIALOG_DATA);
  protected readonly templates = signal<RateRoundingTemplate[] | null>(null);
  protected readonly chosen = signal<RateRoundingTemplate | null>(null);
  protected readonly error = signal('');

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.error.set('');
    try {
      this.templates.set(await this.data.load());
    } catch {
      this.error.set('讀取模板失敗');
    }
  }

  /** JPY · 匯率 0.215 · 四捨五入到十位 */
  protected describe(t: RateRoundingTemplate): string {
    const method = ROUNDING_METHODS.find((m) => m.value === t.rounding?.method)?.label ?? '';
    const digit = ROUNDING_DIGITS.find((d) => d.value === (t.rounding?.digit ?? 0))?.label ?? '';
    return `${t.sourceCurrency} · 匯率 ${t.exchangeRate} · ${method}到${digit}`;
  }

  protected apply(): void {
    const t = this.chosen();
    if (t) this.ref.close(t);
  }
}
