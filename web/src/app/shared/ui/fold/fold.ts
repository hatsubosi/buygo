import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';

/**
 * A row that keeps its content folded away (frontend.md「收合列」): the name,
 * and under it one line that says how things stand now, so most visits need
 * not open it. It is a native `<details>`, so the keyboard and a screen
 * reader get open and closed for free; `open` can be bound to open it from
 * the page, e.g. when something inside went wrong.
 * `<ui-fold heading="登入方式" summary="已綁定 1 種"> … </ui-fold>`
 */
@Component({
  selector: 'ui-fold',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <details [open]="open()" (toggle)="open.set($any($event.target).open)">
      <summary>
        <span class="text">
          <span class="name">{{ heading() }}</span>
          @if (summary()) {
            <span class="now">{{ summary() }}</span>
          }
        </span>
      </summary>
      <div class="body"><ng-content /></div>
    </details>
  `,
  styles: `
    :host {
      display: block;
    }
    summary {
      display: grid;
      grid-template-columns: minmax(0, 1fr) 20px;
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
      justify-self: center;
      width: 9px;
      height: 9px;
      margin-top: -4px;
      border-right: 2px solid var(--text-muted);
      border-bottom: 2px solid var(--text-muted);
      transform: rotate(45deg);
    }
    details[open] > summary::after {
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
    .body {
      border-top: 1px solid var(--line);
    }
  `,
})
export class UiFold {
  readonly heading = input.required<string>();
  /** How things stand now, shown whether open or closed. */
  readonly summary = input('');
  readonly open = model(false);
}
