import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';

import { formatTwd } from '../../core/groupbuy/money-format';
import { UiButton } from '../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../shared/ui/stepper/stepper';

export interface OpenBundlePiece {
  specId: string;
  name: string;
  /** What one costs this member. */
  price: bigint;
  /** The most of it they may claim in the new bundle. */
  max: number;
  /** 每人限購 N, when that is what stops them at `max`. */
  maxReason: string;
}

export interface OpenBundleData {
  pieces: OpenBundlePiece[];
  /** What the whole bundle costs this member: the most they could owe for it today. */
  bundlePrice: bigint;
  /** The member has claimed nothing here yet: their name has not been shown before. */
  firstTime: boolean;
  /** An earlier try whose outcome is unknown: shown locked, to be sent as it was. */
  unresolved?: { specId: string; quantity: number }[];
  /**
   * Rejects with the sentence to show; the dialog then stays open. An
   * OpeningUnknownError locks the choice.
   */
  run: (pieces: { specId: string; quantity: number }[]) => Promise<void>;
}

/** Neither the save nor the read after it answered: the bundle may be open. */
export class OpeningUnknownError extends Error {
  constructor() {
    super('不確定剛才那一次有沒有開成。確認之前不能改認領的子項目，請再試一次。');
  }
}

/**
 * Opening a new bundle: the member picks what they claim, is told what falls
 * to its owner, and confirms (design: 開新的一套).
 */
@Component({
  selector: 'app-open-bundle-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogCancel, UiDialogFrame, UiStepper],
  template: `
    <ui-dialog-frame title="開新的一套" [error]="error()">
      <ul class="pieces">
        @for (p of data.pieces; track p.specId) {
          <li>
            <span>{{ p.name }} · {{ money(p.price) }}</span>
            <ui-stepper
              [label]="p.name + ' 數量'"
              [itemName]="p.name"
              [value]="quantityOf(p.specId)"
              [max]="p.max"
              [maxReason]="p.maxReason"
              [disabled]="locked()"
              (valueChange)="choose(p.specId, $event)"
            />
          </li>
        }
      </ul>
      <p>你當主人。截止時沒有人認領的子項目會歸你，也由你付這部分的錢。</p>
      <p data-testid="estimate">
        你認領 {{ count() }} 個，約
        {{ money(claimed()) }}（估計）。如果都沒有人認領，照現在的價格你最多要付
        {{ money(data.bundlePrice) }}（估計）。
      </p>
      <p>主辦人也可能在截止前先下單，那時沒有人認領的就會歸你。</p>
      @if (data.firstTime) {
        <p class="note">你的名稱會顯示給登入的人看</p>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>先不要</button>
        <button
          uiButton="primary"
          [disabled]="count() === 0"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          {{ locked() ? '再試一次' : '開這一套，我當主人' }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .pieces {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
      padding: 8px 0;
      border-bottom: 1px solid var(--line);
      overflow-wrap: anywhere;
    }
    .note {
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class OpenBundleDialog {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<OpenBundleData>(DIALOG_DATA);
  private readonly chosen = signal<ReadonlyMap<string, number>>(
    new Map(this.data.unresolved?.map((p) => [p.specId, p.quantity])),
  );
  protected readonly locked = signal(!!this.data.unresolved);
  protected readonly error = signal(this.data.unresolved ? new OpeningUnknownError().message : '');

  protected readonly count = computed(() => [...this.chosen().values()].reduce((n, q) => n + q, 0));
  /** An estimate: nothing is saved yet. */
  protected readonly claimed = computed(() =>
    this.data.pieces.reduce((s, p) => s + p.price * BigInt(this.quantityOf(p.specId)), 0n),
  );

  protected money(amount: bigint): string {
    return formatTwd(amount);
  }

  protected quantityOf(specId: string): number {
    return this.chosen().get(specId) ?? 0;
  }

  protected choose(specId: string, quantity: number): void {
    this.chosen.update((m) => new Map(m).set(specId, quantity));
  }

  protected async confirm(): Promise<void> {
    const pieces = this.data.pieces
      .map((p) => ({ specId: p.specId, quantity: this.quantityOf(p.specId) }))
      .filter((p) => p.quantity > 0);
    if (pieces.length === 0 || this.ref.submitting()) return;
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(pieces);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.locked.set(err instanceof OpeningUnknownError);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
