import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  model,
  signal,
  untracked,
} from '@angular/core';
import { tokenMs } from '../../utils/motion';
import { UiCollapse } from '../collapse/collapse';
import { UiTag } from '../tag/tag';

/**
 * A row that keeps its content folded away (frontend.md「收合列」): the name,
 * and under it one line that says how things stand now, so most visits need
 * not open it. It is a native `<details>`, so the keyboard and a screen
 * reader get open and closed for free; `open` can be bound to open it from
 * the page, e.g. when something inside went wrong. The content folds away and
 * back with the slow motion (frontend.md「動作」): the `<details>` stays open
 * until the content has finished closing.
 * On a settings page the line under the name repeats what the fields inside
 * say, so `closedOnly` hides it while the row is open, and `mark` puts a
 * small label beside the arrow (「改過」).
 * `<ui-fold heading="登入方式" summary="已綁定 1 種"> … </ui-fold>`
 */
@Component({
  selector: 'ui-fold',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiCollapse, UiTag],
  host: { '[class.closed-only]': 'closedOnly()', '[class.is-open]': 'open()' },
  template: `
    <details [open]="shown()" (toggle)="toggled($any($event.target).open)">
      <summary (click)="press($event)">
        <span class="text">
          <span class="name">{{ heading() }}</span>
          @if (summary()) {
            <span class="now">{{ summary() }}</span>
          }
        </span>
        @if (mark()) {
          <ui-tag tone="selected" class="mark">{{ mark() }}</ui-tag>
        }
      </summary>
      <div class="body" [uiCollapse]="open()"><ng-content /></div>
    </details>
  `,
  styles: `
    :host {
      display: block;
    }
    summary {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto 20px;
      gap: 10px;
      align-items: center;
      min-height: 64px;
      box-sizing: border-box;
      padding: 10px 14px;
      border-radius: inherit;
      cursor: pointer;
      list-style: none;
    }
    summary::-webkit-details-marker {
      display: none;
    }
    summary:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: -2px;
    }
    summary::after {
      content: '';
      grid-column: 3;
      justify-self: center;
      width: 9px;
      height: 9px;
      margin-top: -4px;
      border-right: 2px solid var(--text-muted);
      border-bottom: 2px solid var(--text-muted);
      transform: rotate(45deg);
    }
    summary::after {
      transition:
        transform var(--t-slow) var(--ease),
        margin-top var(--t-slow) var(--ease);
    }
    :host(.is-open) summary::after {
      margin-top: 4px;
      transform: rotate(-135deg);
    }
    .name {
      display: block;
      font-size: 16px;
      font-weight: 700;
      line-height: 1.4;
    }
    .now {
      display: block;
      color: var(--text-muted);
      font-size: 14px;
      line-height: 1.45;
    }
    :host(.closed-only.is-open) .now {
      display: none;
    }
    .body {
      border-top: 1px solid var(--line);
    }
  `,
})
export class UiFold {
  readonly heading = input.required<string>();
  /** How things stand now, shown whether open or closed. */
  readonly summary = input('');
  /** The summary only stands in for what is folded away: hidden while open. */
  readonly closedOnly = input(false, { transform: booleanAttribute });
  /** A small label at the right of the row, e.g. 「改過」. */
  readonly mark = input('');
  readonly open = model(false);

  /** What the `<details>` is given: open, and still open while the content closes. */
  protected readonly shown = signal(false);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    effect(() => {
      const open = this.open();
      untracked(() => {
        clearTimeout(this.timer);
        const ms = open || !this.shown() ? 0 : tokenMs(this.host, '--t-slow');
        if (ms <= 0) this.shown.set(open);
        else this.timer = setTimeout(() => this.shown.set(false), ms);
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  /** The row is pressed: the page's `open` leads, and the `<details>` follows it. */
  protected press(event: Event): void {
    event.preventDefault();
    this.open.update((open) => !open);
  }

  /**
   * The browser opened or closed it by itself (find in page opens a closed
   * one to show a match): follow it. Our own changes come back here too, as
   * what `shown` already says.
   */
  protected toggled(open: boolean): void {
    if (open !== this.shown()) this.open.set(open);
  }
}
