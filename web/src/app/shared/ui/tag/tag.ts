import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * Color pairs from frontend.md「狀態的顏色」(background / text):
 * neutral = line / text-muted, selected = selected / accent-hover,
 * warn = warn-bg / warn, sunken = surface-sunken / text-muted,
 * danger = danger-bg / danger, info = selected / accent-hover.
 */
export type UiTagTone = 'neutral' | 'selected' | 'warn' | 'sunken' | 'danger' | 'info';

/** Every status in the table, with its tone. Screens pick from here, never a color. */
export const STATUS_TONES = {
  product: {
    未下單: 'neutral',
    下單完成: 'selected',
    海外抵達: 'selected',
    海外發送: 'selected',
    國內抵達: 'warn',
    發送完成: 'sunken',
    失敗: 'danger',
  },
  payment: { 尚未付款: 'neutral', 部分付款: 'warn', 已付清: 'selected', 溢付: 'info' },
  attendance: { 到齊: 'selected', 還沒到齊: 'neutral' },
  groupBuy: { 草稿: 'neutral', 已封存: 'neutral', 開放中: 'selected', 已截止: 'sunken' },
  announcement: { 顯示中: 'selected', 還沒開始: 'warn', 已結束: 'sunken' },
  cost: { 預估中: 'warn', 已確定分攤: 'selected', '主辦人吸收（不分攤）': 'neutral' },
} as const satisfies Record<string, Record<string, UiTagTone>>;

/** Status tag: 8px corners, 13px bold, no wrapping, not clickable. */
@Component({
  selector: 'ui-tag',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': '"tone-" + tone()' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: inline-block;
      padding: 1px 9px;
      border-radius: var(--radius-tag);
      font-size: 13px;
      font-weight: 700;
      line-height: 1.5;
      white-space: nowrap;
    }
    :host(.tone-neutral) {
      background: var(--line);
      color: var(--text-muted);
    }
    :host(.tone-selected) {
      background: var(--selected);
      color: var(--accent-hover);
    }
    :host(.tone-warn) {
      background: var(--warn-bg);
      color: var(--warn);
    }
    :host(.tone-sunken) {
      background: var(--surface-sunken);
      color: var(--text-muted);
    }
    :host(.tone-danger) {
      background: var(--danger-bg);
      color: var(--danger);
    }
    :host(.tone-info) {
      background: var(--selected);
      color: var(--accent-hover);
    }
  `,
})
export class UiTag {
  readonly tone = input.required<UiTagTone>();
}
