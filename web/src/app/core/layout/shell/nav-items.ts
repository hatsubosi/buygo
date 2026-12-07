import { type User, UserRole } from '../../api/gen/buygo/v1/auth_pb';

export interface NavItem {
  label: string;
  link: string;
  /** routerLinkActive exact match */
  exact: boolean;
}

/**
 * Navigation items for the current user (frontend.md「導覽」). Fixed order:
 * 首頁、我的訂單、我經營的、系統管理、個人 — the ones a user lacks are skipped.
 * 個人 is only on phones (desktop has the avatar menu).
 *
 * Until stage 1 brings GetMe.manages_anything and the new routes, roles decide
 * and the links point at the current pages (/user/dashboard, /manager,
 * /admin/categories).
 */
export function navItems(user: User | null, device: 'desktop' | 'mobile'): NavItem[] {
  const items: NavItem[] = [
    { label: '首頁', link: '/', exact: true },
    { label: '我的訂單', link: '/user/dashboard', exact: false },
  ];
  const role = user?.role;
  if (role === UserRole.CREATOR || role === UserRole.SYS_ADMIN) {
    items.push({ label: '我經營的', link: '/manager', exact: false });
  }
  if (role === UserRole.SYS_ADMIN) {
    items.push({ label: '系統管理', link: '/admin/categories', exact: false });
  }
  if (device === 'mobile') {
    items.push({ label: '個人', link: '/user', exact: true });
  }
  return items;
}

/** First character of the display name, for the avatar. */
export function avatarInitial(name: string): string {
  return Array.from(name.trim())[0] ?? '?';
}
