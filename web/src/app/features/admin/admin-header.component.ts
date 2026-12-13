import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
  Injector,
  input,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';

export type AdminTabId = 'users' | 'group-buys' | 'events' | 'templates' | 'announcements';

/** The tabs of 系統管理 in their fixed order (frontend.md「導覽」). */
export const ADMIN_TABS: readonly {
  id: AdminTabId;
  label: string;
  path: string;
}[] = [
  { id: 'users', label: '使用者', path: '/admin/users' },
  { id: 'group-buys', label: '所有團購', path: '/admin/group-buys' },
  { id: 'events', label: '所有活動', path: '/admin/events' },
  { id: 'templates', label: '模板', path: '/admin/templates' },
  { id: 'announcements', label: '公告', path: '/admin/announcements' },
];

/**
 * The heading and the tab bar every 系統管理 page starts with. On narrow
 * screens the bar scrolls sideways inside itself (never the page), and the
 * current tab is scrolled into view, as the management tab bar does.
 */
@Component({
  selector: 'app-admin-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  template: `
    <h1>系統管理</h1>
    <nav #tabBar class="tabs" aria-label="系統管理分頁">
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
      min-width: 0;
    }

    h1 {
      margin: 0;
      padding: 8px 0 0;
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
        /* The canvas leaves 16px under the top navigation. */
        padding-top: 16px;
        font-size: 22px;
      }
    }
  `,
})
export class AdminHeaderComponent {
  /** The page being shown. */
  readonly current = input.required<AdminTabId>();

  protected readonly tabs = ADMIN_TABS;
  private readonly tabBar = viewChild.required<ElementRef<HTMLElement>>('tabBar');
  private readonly injector = inject(Injector);

  constructor() {
    afterNextRender(() => this.revealActive(), { injector: this.injector });
  }

  /** Scrolls the bar horizontally (never the page) so the current tab is in view. */
  private revealActive(): void {
    const nav = this.tabBar().nativeElement;
    const active = nav.querySelector<HTMLElement>('a[aria-current="page"]');
    if (!active) return;
    const bar = nav.getBoundingClientRect();
    const link = active.getBoundingClientRect();
    if (link.left < bar.left) nav.scrollLeft -= bar.left - link.left;
    else if (link.right > bar.right) nav.scrollLeft += link.right - bar.right;
  }
}
