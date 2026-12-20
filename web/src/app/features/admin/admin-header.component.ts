import { ChangeDetectionStrategy, Component } from '@angular/core';
import { UiPageHeader } from '../../shared/ui/page/page';
import { UiTabs, type UiTabLink } from '../../shared/ui/tabs/tabs';

/** The tabs of 系統管理 in their fixed order (frontend.md「導覽」). */
export const ADMIN_TABS: readonly UiTabLink[] = [
  { label: '使用者', link: '/admin/users' },
  { label: '所有團購', link: '/admin/group-buys' },
  { label: '所有活動', link: '/admin/events' },
  { label: '模板', link: '/admin/templates' },
  { label: '公告', link: '/admin/announcements' },
];

/**
 * The heading and the tabs every 系統管理 page starts with: the shared page
 * header and tab row. The tab of the page being shown is the one the router
 * is on.
 */
@Component({
  selector: 'app-admin-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiPageHeader, UiTabs],
  template: `
    <ui-page-header heading="系統管理" />
    <ui-tabs label="系統管理分頁" [tabs]="tabs" />
  `,
  styles: `
    :host {
      display: block;
      margin-bottom: 16px;
    }
    ui-page-header {
      margin-bottom: 4px;
    }
  `,
})
export class AdminHeaderComponent {
  protected readonly tabs = ADMIN_TABS;
}
