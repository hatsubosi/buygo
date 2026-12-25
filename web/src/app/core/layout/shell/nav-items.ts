import type { UiIconName } from '../../../shared/ui/icon/icon';
import { type Me, UserRole } from '../../api/gen/buygo/v1/user_pb';

export interface NavItem {
  label: string;
  /** Shown over the label in the phone's bottom nav. */
  icon: UiIconName;
  link: string;
  /** routerLinkActive exact match */
  exact: boolean;
  /** Other paths that belong to this item (the check-in and pickup pages are 我經營的). */
  alsoUnder?: readonly string[];
}

/**
 * Navigation items for the current user (frontend.md「導覽」). Fixed order:
 * 首頁、我的訂單、我經營的、系統管理、個人 — the ones a user lacks are skipped.
 * 個人 is only on phones (desktop has the avatar menu). 我經營的 follows
 * GetMe.manages_anything, not the role; 系統管理 is for sysadmins and links to
 * /admin, which redirects to /admin/users.
 *
 * 我的訂單 goes to /orders.
 */
export function navItems(user: Me | null, device: 'desktop' | 'mobile'): NavItem[] {
  const items: NavItem[] = [
    { label: '首頁', icon: 'home', link: '/', exact: true },
    { label: '我的訂單', icon: 'orders', link: '/orders', exact: false },
  ];
  if (user?.managesAnything) {
    items.push({
      label: '我經營的',
      icon: 'manage',
      link: '/manage',
      exact: false,
      alsoUnder: ['/checkin', '/pickup'],
    });
  }
  if (user?.role === UserRole.SYSADMIN) {
    items.push({ label: '系統管理', icon: 'admin', link: '/admin', exact: false });
  }
  if (device === 'mobile') {
    items.push({ label: '個人', icon: 'person', link: '/me', exact: false });
  }
  return items;
}

/** First character of the display name, for the avatar. */
export function avatarInitial(name: string): string {
  return Array.from(name.trim())[0] ?? '?';
}
