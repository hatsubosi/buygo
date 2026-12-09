import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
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
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { GroupBuy } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiTag } from '../../../shared/ui/tag/tag';
import { deadlineText, groupBuyStatus } from '../home/group-buy-row';

/** The management tabs, in the fixed order (frontend.md「導覽」; no 總覽). */
const TABS = [
  { path: 'progress', label: '到貨進度' },
  { path: 'orders', label: '訂單' },
  { path: 'payments', label: '付款' },
  { path: 'products', label: '商品' },
  { path: 'costs', label: '費用與獲利' },
  { path: 'settings', label: '設定' },
] as const;

/**
 * Head of every group-buy management page (shown by GroupBuyFrameComponent):
 * the path, name, status tag and deadline, then the tab bar; on narrow
 * screens the bar scrolls sideways and the tabs never wrap. Phones get a link back to 我經營的 on top
 * instead of the path (only top-level pages have the bottom navigation).
 */
@Component({
  selector: 'app-group-buy-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, RouterLinkActive, UiIcon, UiTag],
  host: { '(window:resize)': 'updateFade()' },
  template: `
    <a class="back" routerLink="/manage"><ui-icon name="arrow-left" />我經營的</a>
    <div class="head">
      <div class="names">
        <nav class="path" aria-label="路徑"><a routerLink="/manage">我經營的</a> / 團購</nav>
        <h1>{{ title() }}</h1>
      </div>
      <p class="status">
        <ui-tag [tone]="status().tone">{{ status().label }}</ui-tag>
        <span>{{ deadline() }}</span>
      </p>
    </div>
    <nav
      #tabBar
      class="tabs overflow-x-auto"
      aria-label="團購管理"
      [class.more-right]="moreRight()"
      (scroll)="updateFade()"
    >
      @for (tab of tabs; track tab.path) {
        <a
          class="whitespace-nowrap"
          [routerLink]="['/manage/g', groupBuy().id, tab.path]"
          routerLinkActive="on"
          ariaCurrentWhenActive="page"
          >{{ tab.label }}
          @if (tab.path === 'payments' && pendingCount()) {
            <span class="count">{{ pendingCount() }}<span class="sr-only">筆待確認</span></span>
          }
        </a>
      }
    </nav>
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
    h1 {
      margin: 2px 0 0;
      font-size: 22px;
      overflow-wrap: anywhere;
    }
    .status {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px;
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
      background: var(--accent);
      color: var(--on-accent);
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
      .back {
        display: inline-flex;
      }
      .path {
        display: none;
      }
      h1 {
        font-size: 19px;
      }
    }
  `,
})
export class GroupBuyHeaderComponent {
  readonly groupBuy = input.required<GroupBuy>();
  /** Pending payment records, shown on the 付款 tab when above 0 (GetSpecSummary). */
  readonly pendingPayments = input<number | null>(null);
  protected readonly pendingCount = computed(() => this.pendingPayments() ?? 0);
  protected readonly tabs = TABS;
  private readonly tabBar = viewChild.required<ElementRef<HTMLElement>>('tabBar');
  private readonly injector = inject(Injector);
  /** True while tabs are hidden past the right edge of the bar. */
  protected readonly moreRight = signal(false);

  constructor() {
    afterNextRender(() => this.revealActive(), { injector: this.injector });
    inject(Router)
      .events.pipe(
        filter((e) => e instanceof NavigationEnd),
        takeUntilDestroyed(),
      )
      .subscribe(() => afterNextRender(() => this.revealActive(), { injector: this.injector }));
  }

  /** Scrolls the bar horizontally (never the page) so the active tab is in view. */
  private revealActive(): void {
    const nav = this.tabBar().nativeElement;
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
    const nav = this.tabBar().nativeElement;
    this.moreRight.set(nav.scrollWidth > nav.clientWidth + nav.scrollLeft + 1);
  }

  protected readonly title = computed(() => this.groupBuy().settings?.title ?? '');
  protected readonly status = computed(() => groupBuyStatus(this.groupBuy().effectiveStatus));
  protected readonly deadline = computed(() => {
    const d = this.groupBuy().settings?.deadline;
    return deadlineText(this.status().label, d ? timestampDate(d) : undefined, new Date());
  });
}
