import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import type { MessageInitShape } from '@bufbuild/protobuf';

import type {
  Bundle,
  FailBundleRequestSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import {
  type BundleData,
  canFailBundle,
  failText,
  hasUnsettled,
  ownerName,
  shareStillOwedText,
  STATE_LABELS,
  stateOf,
} from './bundle-view';
import { ChangeFlow } from './change-flow';
import { FlowStatusComponent } from './flow-status';

export interface FailDialogData {
  bundleId: string;
  number: number;
  /** Reads the bundle again, and whether the group buy has a confirmed cost share. */
  read: () => Promise<BundleData & { confirmedShare: boolean }>;
  fail: (req: MessageInitShape<typeof FailBundleRequestSchema>) => Promise<unknown>;
}

interface Drawn {
  data: BundleData & { confirmedShare: boolean };
  bundle?: Bundle;
}

/**
 * 整套標成失敗. The request names neither the owner nor the status, so the
 * bundle is read when the dialog opens and both are shown.
 */
@Component({
  selector: 'app-fail-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FlowStatusComponent, UiButton, UiDialogCancel, UiDialogFrame],
  template: `
    <ui-dialog-frame [title]="'第 ' + data.number + ' 套：整套失敗'" [error]="flow.error()">
      <div class="body">
        <app-flow-status [flow]="flow" [numbers]="numbers" (retry)="flow.load()" />
        @if (flow.drawn(); as d) {
          @if (d.bundle; as b) {
            <p data-testid="fail-now">現在：{{ state() }}・主人「{{ owner(b) }}」</p>
          }
          @if (possible()) {
            <p data-testid="change-text">{{ text() }}</p>
            @if (warning(); as w) {
              <p data-testid="share-warning">{{ w }}</p>
            }
          } @else {
            <p>這一套已經不能標成失敗。</p>
          }
        }
      </div>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="danger"
          type="button"
          [submitting]="flow.sending()"
          [disabled]="!flow.ready() || !possible()"
          (click)="confirm()"
        >
          整套標成失敗
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styleUrl: './dialog.css',
})
export class FailDialogComponent {
  private readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<FailDialogData>(DIALOG_DATA);
  protected readonly numbers = new Map([[this.data.bundleId, this.data.number]]);

  protected readonly flow = new ChangeFlow<Drawn>({
    read: async () => {
      const data = await this.data.read();
      return { data, bundle: data.bundles.find((b) => b.id === this.data.bundleId) };
    },
    done: (d) => !!d.bundle?.failedAt,
  });

  constructor() {
    void this.flow.load();
  }

  protected readonly possible = computed(() => {
    const b = this.flow.drawn()?.bundle;
    return !!b && canFailBundle(b);
  });
  protected readonly state = computed(() => {
    const d = this.flow.drawn();
    return d?.bundle ? STATE_LABELS[stateOf(d.bundle, d.data.open)] : '';
  });
  protected readonly text = computed(() => {
    const b = this.flow.drawn()?.bundle;
    return b ? failText(b) : '';
  });
  protected readonly warning = computed(() => {
    const d = this.flow.drawn();
    if (!d?.data.confirmedShare) return '';
    return shareStillOwedText(hasUnsettled(d.data.bundles, this.data.bundleId));
  });

  protected owner(b: Bundle): string {
    return ownerName(b);
  }

  protected async confirm(): Promise<void> {
    const warned = !!this.warning();
    this.ref.submitting.set(true);
    const sent = await this.flow.send(() =>
      this.data.fail({ bundleId: this.data.bundleId, expectedConfirmedShare: warned }),
    );
    this.ref.submitting.set(false);
    if (sent) this.ref.close(true);
  }
}
