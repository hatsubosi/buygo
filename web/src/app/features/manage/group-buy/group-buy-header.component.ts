import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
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
 * Head of every group-buy management page: the path, name, status tag and
 * deadline, then the tab bar. Phones get a link back to 我經營的 on top
 * instead of the path (only top-level pages have the bottom navigation).
 */
@Component({
  selector: 'app-group-buy-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, RouterLinkActive, UiIcon, UiTag],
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
    <nav class="tabs" aria-label="團購管理">
      @for (tab of tabs; track tab.path) {
        <a
          [routerLink]="['/manage/g', groupBuy().id, tab.path]"
          routerLinkActive="on"
          ariaCurrentWhenActive="page"
          >{{ tab.label }}</a
        >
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
      overflow-x: auto;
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
      white-space: nowrap;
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
  protected readonly tabs = TABS;
  protected readonly title = computed(() => this.groupBuy().settings?.title ?? '');
  protected readonly status = computed(() => groupBuyStatus(this.groupBuy().effectiveStatus));
  protected readonly deadline = computed(() => {
    const d = this.groupBuy().settings?.deadline;
    return deadlineText(this.status().label, d ? timestampDate(d) : undefined, new Date());
  });
}
