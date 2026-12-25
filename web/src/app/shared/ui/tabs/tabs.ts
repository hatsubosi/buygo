import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink, RouterLinkActive } from '@angular/router';
import { filter } from 'rxjs';

import { UiTag } from '../tag/tag';

export interface UiTabLink {
  label: string;
  link: string | readonly unknown[];
  /** Something waiting behind the tab, e.g. 「2 待確認」; drawn as an amber tag. */
  note?: string;
}

/**
 * The tabs of a thing with several pages (a group buy's or an event's
 * management): links in one row that never wrap. When they do not fit the row
 * scrolls sideways (never the page), fades at a side while more is hidden
 * there, and brings the current tab into view on arrival. On phones the row
 * runs to the edges of the screen, so it belongs inside the page gutter.
 * `<ui-tabs label="團購管理" [tabs]="tabs" />`
 */
@Component({
  selector: 'ui-tabs',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, RouterLinkActive, UiTag],
  host: { '(window:resize)': 'updateFade()' },
  template: `
    <nav
      #bar
      [attr.aria-label]="label()"
      [class.more-left]="moreLeft()"
      [class.more-right]="moreRight()"
      (scroll)="updateFade()"
    >
      @for (tab of tabs(); track tab.label) {
        <a
          [routerLink]="tab.link"
          routerLinkActive="on"
          ariaCurrentWhenActive="page"
          (isActiveChange)="$event && revealActive()"
          >{{ tab.label }}
          @if (tab.note) {
            <ui-tag tone="warn">{{ tab.note }}</ui-tag>
          }
        </a>
      }
    </nav>
  `,
  styles: `
    :host {
      display: block;
    }
    nav {
      /* The width of a fade at either edge. revealActive reads it and scrolls
         the current tab that far inside an edge, within the row's range. */
      --ui-tabs-fade: 32px;
      display: flex;
      gap: 2px;
      margin: 0 calc(-1 * var(--page-gutter));
      padding: 0 var(--page-gutter);
      overflow-x: auto;
      border-bottom: 1.5px solid var(--edge);
      scrollbar-width: none;
    }
    a {
      display: flex;
      flex: none;
      align-items: center;
      gap: 6px;
      min-height: 46px;
      margin-bottom: -1.5px;
      padding: 0 12px;
      border-bottom: 3px solid transparent;
      color: var(--text-muted);
      text-decoration: none;
      white-space: nowrap;
    }
    a:hover {
      color: var(--text);
    }
    a.on {
      border-bottom-color: var(--accent);
      color: var(--text);
      font-weight: 700;
    }
    a:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: -2px;
    }
    /* Only the mask's alpha counts: its colour is never drawn. A side without
       its class has a fade of 0px. */
    nav.more-left,
    nav.more-right {
      -webkit-mask-image: linear-gradient(
        to right,
        transparent,
        black var(--fade-left, 0px),
        black calc(100% - var(--fade-right, 0px)),
        transparent
      );
      mask-image: linear-gradient(
        to right,
        transparent,
        black var(--fade-left, 0px),
        black calc(100% - var(--fade-right, 0px)),
        transparent
      );
    }
    nav.more-left {
      --fade-left: var(--ui-tabs-fade);
    }
    nav.more-right {
      --fade-right: var(--ui-tabs-fade);
    }
    @media (min-width: 768px) {
      nav {
        margin: 0;
        padding: 0;
      }
    }
  `,
})
export class UiTabs {
  /** What the tabs belong to, for a screen reader: 「團購管理」. */
  readonly label = input.required<string>();
  readonly tabs = input.required<readonly UiTabLink[]>();

  private readonly bar = viewChild<ElementRef<HTMLElement>>('bar');
  private readonly injector = inject(Injector);
  /** True while the row is scrolled away from its start. */
  protected readonly moreLeft = signal(false);
  /** True while tabs are hidden past the right edge of the row. */
  protected readonly moreRight = signal(false);

  constructor() {
    // Once at the start, and again when a note changes the tabs' widths.
    effect(() => {
      this.tabs();
      afterNextRender(() => this.revealActive(), { injector: this.injector });
    });
    inject(Router)
      .events.pipe(
        filter((e) => e instanceof NavigationEnd),
        takeUntilDestroyed(),
      )
      .subscribe(() => afterNextRender(() => this.revealActive(), { injector: this.injector }));
  }

  /**
   * Scrolls the row sideways (never the page) so the current tab is in view,
   * `--ui-tabs-fade` inside its edges where the row can scroll that far (the
   * browser holds scrollLeft within its range).
   * routerLinkActive sets `aria-current` in a microtask and then emits
   * `isActiveChange`, which the template hands to this.
   */
  protected revealActive(): void {
    const nav = this.bar()?.nativeElement;
    if (!nav) return;
    const active = nav.querySelector<HTMLElement>('a[aria-current="page"]');
    if (active) {
      const row = nav.getBoundingClientRect();
      const link = active.getBoundingClientRect();
      const fade = parseFloat(getComputedStyle(nav).getPropertyValue('--ui-tabs-fade')) || 0;
      const start = row.left + fade;
      const end = row.right - fade;
      if (link.left < start) nav.scrollLeft -= start - link.left;
      else if (link.right > end) nav.scrollLeft += link.right - end;
    }
    this.updateFade();
  }

  /** Shows the fade at each side while the row can still scroll that way. */
  protected updateFade(): void {
    const nav = this.bar()?.nativeElement;
    if (!nav) return;
    this.moreLeft.set(nav.scrollLeft > 1);
    this.moreRight.set(nav.scrollWidth > nav.clientWidth + nav.scrollLeft + 1);
  }
}
