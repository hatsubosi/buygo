import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * The five looks a status can take (frontend.md「狀態的顏色」). The look says
 * whether anyone has to act; the words say which status it is.
 * neutral: grey ground, not started or nothing to do.
 * selected: blue ground, under way.
 * warn: yellow ground, someone has to act or the deadline is near.
 * danger: pink ground, failed.
 * done / closed: a stamp (outline, no ground) for a result that will not
 * change, green when it is a completion and grey otherwise.
 */
export type UiTagTone = 'neutral' | 'selected' | 'warn' | 'danger' | 'done' | 'closed';

/** Every status in the table, with its tone. Screens pick from here, never a color. */
export const STATUS_TONES = {
  product: {
    未下單: 'neutral',
    下單完成: 'selected',
    海外抵達: 'selected',
    海外發送: 'selected',
    國內抵達: 'warn',
    發送完成: 'done',
    失敗: 'danger',
  },
  payment: { 尚未付款: 'neutral', 部分付款: 'warn', 已付清: 'done', 溢付: 'warn' },
  attendance: { 到齊: 'done', 還沒到齊: 'neutral' },
  groupBuy: { 草稿: 'neutral', 已封存: 'neutral', 開放中: 'selected', 已截止: 'closed' },
  proposal: { 待審核: 'selected', 已接受: 'done', 已拒絕: 'danger', 已取消: 'neutral' },
  announcement: { 顯示中: 'selected', 還沒開始: 'neutral', 已結束: 'closed' },
  cost: { 預估中: 'warn', 已確定分攤: 'done', '主辦人吸收（不分攤）': 'neutral' },
} as const satisfies Record<string, Record<string, UiTagTone>>;

/**
 * Status tag: 24px high, 13px bold, no wrapping, not clickable.
 * `fresh` is for a stamp whose result came about just now, on this screen: it
 * comes down once (the slow duration; nothing when the device asks for less
 * motion). A stamp that was already there when the page arrived is not fresh.
 */
@Component({
  selector: 'ui-tag',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': '"tone-" + tone()', '[class.is-fresh]': 'fresh()' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      box-sizing: border-box;
      height: 24px;
      padding: 0 8px;
      border-radius: var(--radius-tag);
      font-size: 13px;
      font-weight: 700;
      line-height: 1;
      white-space: nowrap;
      vertical-align: middle;
    }
    :host(.tone-neutral) {
      background: var(--surface-sunken);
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
    :host(.tone-danger) {
      background: var(--danger-bg);
      color: var(--danger);
    }
    :host(.tone-done),
    :host(.tone-closed) {
      border: 2px solid currentColor;
      font-size: 14px;
      font-weight: 900;
      letter-spacing: 0.08em;
    }
    :host(.tone-done) {
      color: var(--ok);
    }
    :host(.tone-closed) {
      color: var(--text-muted);
    }
    /* The one motion with a curve of its own: it overshoots, like a stamp landing. */
    :host(.is-fresh) {
      animation: ui-tag-press var(--t-slow) cubic-bezier(0.2, 0.9, 0.3, 1.3);
    }
    @keyframes ui-tag-press {
      from {
        opacity: 0;
        transform: scale(1.8) rotate(-12deg);
      }
    }
  `,
})
export class UiTag {
  readonly tone = input.required<UiTagTone>();
  readonly fresh = input(false, { transform: booleanAttribute });
}
