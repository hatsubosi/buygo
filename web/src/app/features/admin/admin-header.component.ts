import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';

export type AdminTabId = 'users' | 'group-buys' | 'events' | 'templates' | 'announcements';

/**
 * The tabs of 系統管理 in their fixed order (frontend.md「導覽」). A tab is
 * listed only once its page exists: the work item that adds a page sets
 * `built` on its tab (6-5 and 6-6 have theirs to turn on).
 */
export const ADMIN_TABS: readonly {
  id: AdminTabId;
  label: string;
  path: string;
  built: boolean;
}[] = [
  { id: 'users', label: '使用者', path: '/admin/users', built: true },
  { id: 'group-buys', label: '所有團購', path: '/admin/group-buys', built: false },
  { id: 'events', label: '所有活動', path: '/admin/events', built: false },
  { id: 'templates', label: '模板', path: '/admin/templates', built: false },
  { id: 'announcements', label: '公告', path: '/admin/announcements', built: true },
];

/** The heading and the tab bar every 系統管理 page starts with. */
@Component({
  selector: 'app-admin-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  template: `
    <h1>系統管理</h1>
    <nav class="tabs" aria-label="系統管理分頁">
      @for (tab of tabs; track tab.id) {
        <a
          class="tab"
          [class.active]="tab.id === current()"
          [routerLink]="tab.path"
          [attr.aria-current]="tab.id === current() ? 'page' : null"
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

    h1 {
      margin: 0;
      padding: 8px 4px 0;
      font-size: 19px;
      font-weight: 700;
    }

    .tabs {
      display: flex;
      gap: 4px;
      border-bottom: 1px solid var(--line);
      overflow-x: auto;
      white-space: nowrap;
    }

    .tab {
      flex: none;
      display: flex;
      align-items: center;
      min-height: 44px;
      padding: 0 14px;
      color: var(--text-muted);
      text-decoration: none;
    }

    .tab.active {
      border-bottom: 2px solid var(--accent);
      color: var(--text);
      font-weight: 700;
    }

    @media (min-width: 768px) {
      h1 {
        font-size: 22px;
      }
    }
  `,
})
export class AdminHeaderComponent {
  /** The page being shown. */
  readonly current = input.required<AdminTabId>();

  protected readonly tabs = ADMIN_TABS.filter((t) => t.built);
}
