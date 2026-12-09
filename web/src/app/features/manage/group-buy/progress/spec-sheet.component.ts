import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, type Signal } from '@angular/core';
import type { SpecSummaryRow } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { fullName } from './progress-actions';
import { SpecPanelComponent } from './spec-panel.component';

export interface SpecSheetData {
  groupBuyId: string;
  /** Follows the page's overview, so a re-read reaches the open sheet. */
  row: Signal<SpecSummaryRow | undefined>;
  disabled: boolean;
  /** QUANTITY_EXCEEDED: the page reads the overview again. */
  onStale: () => void;
}

/** The phone's bottom sheet around the single-spec panel; closes with `true` after a move. */
@Component({
  selector: 'app-spec-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, SpecPanelComponent],
  template: `
    <ui-dialog-frame [title]="title">
      @if (data.row(); as row) {
        <app-spec-panel
          [groupBuyId]="data.groupBuyId"
          [row]="row"
          [disabled]="data.disabled"
          [hideTitle]="true"
          (moved)="ref.close(true)"
          (stale)="data.onStale()"
        />
      }
    </ui-dialog-frame>
  `,
})
export class SpecSheetComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<SpecSheetData>(DIALOG_DATA);
  protected readonly title = fullName(this.data.row());
}
