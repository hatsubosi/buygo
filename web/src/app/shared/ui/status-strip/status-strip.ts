import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

export type UiStripState = 'open' | 'closing' | 'closed';

const LABELS: Record<UiStripState, string> = {
  open: '開放中',
  closing: '最後 24 小時',
  closed: '已截止',
};

/**
 * The block at the top of a group-buy page (frontend.md「團購頁的規則」):
 * state label and a big line on the left, the deadline on the right.
 */
@Component({
  selector: 'ui-status-strip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': '"state-" + state()' },
  template: `
    <div class="main">
      <span class="label">{{ stateLabel() }}</span>
      <span class="big">{{ headline() }}</span>
    </div>
    <div class="deadline">
      <span class="caption">截止時間</span>
      <span class="when">{{ deadline() }}</span>
    </div>
  `,
  styles: `
    :host {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      padding: 12px 14px;
      border: 1px solid;
      border-radius: var(--radius-card);
      font-size: 15px;
    }
    :host(.state-open) {
      border-color: var(--accent);
      background: var(--selected);
    }
    :host(.state-closing) {
      border-color: var(--warn);
      background: var(--warn-bg);
    }
    :host(.state-closed) {
      border-color: var(--line);
      background: var(--surface-sunken);
    }
    .main {
      display: flex;
      flex-direction: column;
      line-height: 1.25;
    }
    .label {
      font-size: 13px;
      font-weight: 700;
    }
    :host(.state-open) .label {
      color: var(--accent);
    }
    :host(.state-closing) .label {
      color: var(--warn);
    }
    :host(.state-closed) .label {
      color: var(--text-muted);
    }
    .big {
      font-size: 24px;
      font-weight: 700;
    }
    .deadline {
      display: flex;
      flex-direction: column;
      align-items: flex-end;
      font-size: 13px;
      line-height: 1.35;
    }
    .caption {
      color: var(--text-muted);
    }
    .when {
      font-weight: 700;
    }
  `,
})
export class UiStatusStrip {
  readonly state = input.required<UiStripState>();
  /** 「還有 15 天」「剩 5 小時 12 分」「無法再下單」 */
  readonly headline = input.required<string>();
  /** Already formatted by the caller (local-time.ts). */
  readonly deadline = input.required<string>();
  /** Replaces the state's label, e.g. 草稿 or 已封存 on a closed strip. */
  readonly label = input('');
  protected readonly stateLabel = computed(() => this.label() || LABELS[this.state()]);
}
