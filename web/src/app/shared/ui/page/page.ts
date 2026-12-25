import { ChangeDetectionStrategy, Component, booleanAttribute, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { UiIcon } from '../icon/icon';

/**
 * The frame of a page: at most `--page-max` wide, centred, with the page
 * gutter left and right. It also keeps the page's last element clear of a
 * fixed bottom bar (`uiBottomBar` reports its height), so no page reserves
 * that room itself. What goes inside decides its own narrower width.
 * `sub` is for a page under a frame's head (a tab of a group buy's
 * management): the frame has already left the room on top.
 */
@Component({
  selector: 'ui-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.sub]': 'sub()' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: block;
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto;
      padding: 14px var(--page-gutter) calc(24px + var(--bottom-bar-height, 0px));
    }
    @media (min-width: 768px) {
      :host {
        padding-top: 24px;
        padding-bottom: calc(48px + var(--bottom-bar-height, 0px));
      }
    }
    :host(.sub) {
      padding-top: 0;
    }
  `,
})
export class UiPage {
  /** Under a frame's head: no room on top. */
  readonly sub = input(false, { transform: booleanAttribute });
}

/**
 * The top of a page: a link back to where the page hangs (pages under the
 * phone's bottom navigation have none), the page's one `h1`, and under it
 * whatever the page projects as its state line (a tag, a deadline). `lead` is
 * one quiet line over the heading (the home page's greeting).
 * `[uiPageActions]` content sits at the right of the heading.
 *
 * Headings come in two sizes only: a page (24px, 30px from 900px) and, with
 * `big`, a page that is one sheet — a group buy, an event, one order (28px,
 * 40px). The heading is where focus lands after navigation
 * (core/layout/page-arrival), so it is left out until there is a name to show.
 *
 * `sub` is for a page inside a frame that already shows the `h1` (a tab of a
 * group buy's management, or a page under one): its heading is an `h2`, 20px.
 * That `h2` keeps `--ui-page-heading-basis` (8em where no page sets it)
 * before the actions go under it; the payments board and the orders page
 * of a group buy set 3em.
 */
@Component({
  selector: 'ui-page-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiIcon],
  host: { '[class.sub]': 'sub()' },
  template: `
    @if (backLabel(); as label) {
      <a class="back" [routerLink]="backLink()"
        ><ui-icon name="chevron-left" [size]="16" />{{ label }}</a
      >
    }
    @if (lead(); as words) {
      <p class="lead">{{ words }}</p>
    }
    @if (heading(); as text) {
      <div class="head">
        @if (sub()) {
          <h2 data-page-heading>{{ text }}</h2>
        } @else {
          <h1 data-page-heading [class.big]="big()">{{ text }}</h1>
        }
        <div class="acts"><ng-content select="[uiPageActions]" /></div>
      </div>
    }
    <div class="state"><ng-content /></div>
  `,
  styles: `
    :host {
      display: block;
    }
    .back {
      display: inline-flex;
      align-items: center;
      gap: 4px;
      min-height: 44px;
      color: var(--text-muted);
      font-size: 14px;
      text-decoration: none;
    }
    .lead {
      margin: 0;
      color: var(--text-muted);
      font-size: 14px;
    }
    .head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: 8px 16px;
    }
    h1,
    h2 {
      flex: 1 1 12em;
      min-width: 0;
      margin: 0;
      font-size: 24px;
      font-weight: 900;
      line-height: 1.25;
      overflow-wrap: anywhere;
    }
    h2 {
      flex-basis: var(--ui-page-heading-basis, 8em);
      font-size: 20px;
    }
    /* The frame above ends in a line (the tabs): keep the row clear of what follows. */
    :host(.sub) .head {
      align-items: center;
      margin-bottom: 12px;
    }
    h1.big {
      font-size: 28px;
    }
    .acts {
      display: flex;
      flex: none;
      align-items: center;
      gap: 8px;
    }
    .state {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
      margin: 6px 0 12px;
      font-weight: 700;
    }
    .acts:empty,
    .state:empty {
      display: none;
    }
    @media (min-width: 900px) {
      h1 {
        font-size: 30px;
      }
      h1.big {
        font-size: 40px;
      }
    }
  `,
})
export class UiPageHeader {
  /** The words of the link back; without them there is no link. */
  readonly backLabel = input<string>();
  readonly backLink = input<string | readonly unknown[]>('/');
  readonly lead = input<string>();
  /** The page's name; nothing is drawn for it while it is unknown. */
  readonly heading = input<string | null>();
  readonly big = input(false, { transform: booleanAttribute });
  /** The page sits inside a frame that has the `h1`: the heading is an `h2`. */
  readonly sub = input(false, { transform: booleanAttribute });
}
