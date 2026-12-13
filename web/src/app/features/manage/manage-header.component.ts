import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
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
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiTag, type UiTagTone } from '../../shared/ui/tag/tag';

export interface ManageTab {
  path: string;
  label: string;
}

/**
 * Head of every management page of a group buy or an event (shown by the
 * group-buy and event frames):
 * the path, name, status tag and deadline, then the tab bar; on narrow
 * screens the bar scrolls sideways and the tabs never wrap. Phones get a link back to 我經營的 on top
 * instead of the path (only top-level pages have the bottom navigation).
 * The name and status stay blank until they are read, so the way back and the
 * tabs are there while loading and after a failure.
 */
@Component({
  selector: 'app-manage-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, RouterLinkActive, UiIcon, UiTag],
  host: { '(window:resize)': 'updateFade()' },
  template: `
    <a class="back" [class.back--only]="missing()" routerLink="/manage"
      ><ui-icon name="chevron-left" />我經營的</a
    >
    @if (!missing()) {
      <div class="head">
        <div class="names">
          <nav class="path" aria-label="路徑">
            <a routerLink="/manage">我經營的</a> / {{ kind() }}
          </nav>
          @if (title()) {
            <h1>{{ title() }}</h1>
          } @else {
            <div class="blank" aria-hidden="true">&nbsp;</div>
          }
        </div>
        <p class="status">
          @if (statusLabel()) {
            <ui-tag [tone]="statusTone()">{{ statusLabel() }}</ui-tag>
          }
          <span>{{ deadline() }}</span>
        </p>
      </div>
      <nav
        #tabBar
        class="tabs overflow-x-auto"
        [attr.aria-label]="kind() + '管理'"
        [class.more-right]="moreRight()"
        (scroll)="updateFade()"
      >
        @for (tab of tabs(); track tab.path) {
          <a
            class="whitespace-nowrap"
            [routerLink]="[base(), tab.path]"
            routerLinkActive="on"
            ariaCurrentWhenActive="page"
            >{{ tab.label }}
            @if (tab.path === 'payments' && pendingCount()) {
              <span class="count">{{ pendingCount() }} 待確認</span>
            }
          </a>
        }
      </nav>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    .back {
      display: none;
      align-items: center;
      gap: 6px;
      min-height: 44px;
      color: var(--text-muted);
      text-decoration: none;
    }
    .back--only {
      display: inline-flex;
      align-self: flex-start;
    }
    .head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: 8px 16px;
    }
    .path {
      color: var(--text-muted);
      font-size: 13px;
    }
    .path a {
      color: inherit;
    }
    h1,
    .blank {
      margin: 2px 0 0;
      font-size: 22px;
      line-height: 1.3;
      overflow-wrap: anywhere;
    }
    .status {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
      min-height: 24px;
      margin: 0;
      color: var(--text-muted);
      font-size: 13px;
    }
    .tabs {
      display: flex;
      gap: 4px;
      border-bottom: 1px solid var(--line);
    }
    .tabs a {
      flex: none;
      display: inline-flex;
      align-items: center;
      min-height: 44px;
      padding: 0 14px;
      border-bottom: 2px solid transparent;
      color: var(--text-muted);
      text-decoration: none;
    }
    .count {
      margin-left: 6px;
      padding: 0 7px;
      border-radius: 999px;
      background: var(--warn-bg);
      color: var(--warn);
      font-size: 12px;
      font-weight: 700;
      line-height: 20px;
    }
    .tabs.more-right {
      -webkit-mask-image: linear-gradient(to right, #000 calc(100% - 32px), transparent);
      mask-image: linear-gradient(to right, #000 calc(100% - 32px), transparent);
    }
    .tabs a:hover {
      color: var(--text);
    }
    .tabs a.on {
      border-bottom-color: var(--accent);
      color: var(--text);
      font-weight: 700;
    }
    @media (max-width: 767px) {
      .status {
        width: 100%;
      }
      .back {
        display: inline-flex;
      }
      .path {
        display: none;
      }
      h1,
      .blank {
        font-size: 19px;
      }
    }
  `,
})
export class ManageHeaderComponent {
  /** 「團購」 or 「活動」: the path's last step and the tab bar's name. */
  readonly kind = input.required<string>();
  /** Empty until read. */
  readonly title = input.required<string>();
  /** The thing is not there: only the link back to 我經營的 shows. */
  readonly missing = input(false);
  readonly statusLabel = input.required<string>();
  readonly statusTone = input.required<UiTagTone>();
  /** 「還有 3 天 · 12/18（五）23:59 截止」 and the like. */
  readonly deadline = input.required<string>();
  readonly tabs = input.required<readonly ManageTab[]>();
  /** The URL the tab paths hang under, e.g. /manage/g/<id>. */
  readonly base = input.required<string>();
  /** Pending payment records, shown on the 付款 tab when above 0. */
  readonly pendingPayments = input<number | null>(null);
  protected readonly pendingCount = computed(() => this.pendingPayments() ?? 0);
  private readonly tabBar = viewChild<ElementRef<HTMLElement>>('tabBar');
  private readonly injector = inject(Injector);
  /** True while tabs are hidden past the right edge of the bar. */
  protected readonly moreRight = signal(false);

  constructor() {
    // Once at the start, and again when the pending count changes the tabs' widths.
    effect(() => {
      this.pendingCount();
      afterNextRender(() => this.revealActive(), { injector: this.injector });
    });
    inject(Router)
      .events.pipe(
        filter((e) => e instanceof NavigationEnd),
        takeUntilDestroyed(),
      )
      .subscribe(() => afterNextRender(() => this.revealActive(), { injector: this.injector }));
  }

  /** Scrolls the bar horizontally (never the page) so the active tab is in view. */
  private revealActive(): void {
    const nav = this.tabBar()?.nativeElement;
    if (!nav) return;
    const active = nav.querySelector<HTMLElement>('a[aria-current="page"]');
    if (active) {
      const bar = nav.getBoundingClientRect();
      const link = active.getBoundingClientRect();
      if (link.left < bar.left) nav.scrollLeft -= bar.left - link.left;
      else if (link.right > bar.right) nav.scrollLeft += link.right - bar.right;
    }
    this.updateFade();
  }

  /** Shows the right-edge fade while the bar can still scroll right. */
  protected updateFade(): void {
    const nav = this.tabBar()?.nativeElement;
    if (!nav) return;
    this.moreRight.set(nav.scrollWidth > nav.clientWidth + nav.scrollLeft + 1);
  }
}
