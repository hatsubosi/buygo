import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code } from '@connectrpc/connect';
import { AuthService } from '../../../core/auth/auth.service';
import {
  type AdminUser,
  type LoginProvider,
  UserRole,
} from '../../../core/api/gen/buygo/v1/user_pb';
import { linkedProviderLabels } from '../../../core/auth/login-providers';
import { Busy } from '../../../core/layout/busy';
import { AdminUsersService } from '../../../core/user/admin-users.service';
import { AdminHeaderComponent } from '../admin-header.component';
import { UiButton } from '../../../shared/ui/button/button';
import { UiConfirmDialog } from '../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { UiFilters, type UiFilterOption } from '../../../shared/ui/filters/filters';
import { UiInput } from '../../../shared/ui/field/field';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiMore } from '../../../shared/ui/more/more';
import { UiReread } from '../../../shared/ui/reread/reread';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../shared/ui/tag/tag';
import { loadErrorReason, rpcErrorText } from '../../../shared/utils/rpc-error';
import { UiPage } from '../../../shared/ui/page/page';
import { formatDate } from '../../../shared/utils/local-time';

export const PAGE_SIZE = 20;
const SEARCH_DELAY_MS = 300;

/** Role names of GLOSSARY.md, in the order of the role select. */
export const ROLE_OPTIONS: readonly { value: UserRole; label: string }[] = [
  { value: UserRole.USER, label: '使用者' },
  { value: UserRole.ORGANIZER, label: '主辦人' },
  { value: UserRole.SYSADMIN, label: '系統管理員' },
];

export function roleLabel(role: UserRole): string {
  return ROLE_OPTIONS.find((o) => o.value === role)?.label ?? '使用者';
}

/** 登入方式 column: 「Discord、LINE」, 「—」 for none. */
export function providersText(linked: readonly LoginProvider[]): string {
  return linkedProviderLabels(linked).join('、') || '—';
}

const NO_ACTIVITY = '沒有經營中的';

/** 經營中 cell: what the user created, and how many more they manage. */
export function activityText(user: AdminUser): string {
  const made: string[] = [];
  if (user.groupBuysCreated > 0) made.push(`${user.groupBuysCreated} 個團購`);
  if (user.eventsCreated > 0) made.push(`${user.eventsCreated} 個活動`);
  const parts: string[] = [];
  if (made.length > 0) parts.push(`創建 ${made.join('、')}`);
  // managedCount counts group buys and events together.
  if (user.managedCount > 0) parts.push(`管理 ${user.managedCount} 個團購或活動`);
  return parts.join('，') || NO_ACTIVITY;
}

/** The pressed filter of the list: a role, 已停權, or everything. */
export type UserFilter = 'all' | 'suspended' | UserRole;

/** The sentence for a failed role change or suspension (shown inside the confirm dialog). */
export function changeErrorText(err: unknown): string {
  return rpcErrorText(err, {
    [Code.FailedPrecondition]: '不能變更自己的角色或停權狀態',
    [Code.PermissionDenied]: '只有系統管理員可以這樣做',
    [Code.NotFound]: '找不到這位使用者，請重新整理列表',
  });
}

/**
 * /admin/users: a list (one block per user on phones, columns under a header
 * from 768px) with search, five filters (every user, one role, or 已停權),
 * change a role, suspend or restore, all in the row.
 * Both changes ask for confirmation; a failure shows in the dialog. The row
 * then shows what the server returned; if it no longer matches an active
 * filter the list is read again, so the rows and the count stay true.
 */
@Component({
  selector: 'app-admin-users',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    AdminHeaderComponent,
    UiButton,
    UiPage,
    UiFilters,
    UiIcon,
    UiInput,
    UiMore,
    UiReread,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiTag,
  ],
  templateUrl: './admin-users.component.html',
  styleUrl: './admin-users.component.css',
})
export class AdminUsersComponent implements OnInit {
  private readonly users = inject(AdminUsersService);
  private readonly dialogs = inject(UiDialog);
  private readonly auth = inject(AuthService);
  private readonly busy = inject(Busy);

  protected readonly roleOptions = ROLE_OPTIONS;
  protected readonly filterOptions: UiFilterOption<UserFilter>[] = [
    { value: 'all', label: '全部' },
    ...ROLE_OPTIONS,
    { value: 'suspended', label: '已停權' },
  ];
  protected readonly roleLabel = roleLabel;
  protected readonly rows = signal<AdminUser[]>([]);
  protected readonly total = signal(0);
  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly moreError = signal('');
  protected readonly query = signal('');
  protected readonly roleFilter = signal<UserRole>(UserRole.UNSPECIFIED);
  protected readonly suspendedOnly = signal(false);
  /** A list request that starts at the first page is running. */
  protected readonly refreshing = signal(false);
  protected readonly filtered = computed(
    () => this.query() !== '' || this.roleFilter() !== UserRole.UNSPECIFIED || this.suspendedOnly(),
  );
  protected readonly filter = computed<UserFilter>(() =>
    this.suspendedOnly() ? 'suspended' : this.roleFilter() || 'all',
  );
  protected readonly selfId = computed(() => this.auth.user()?.id ?? '');
  protected readonly hasMore = computed(() => this.rows().length < this.total());

  private searchTimer: ReturnType<typeof setTimeout> | undefined;
  /** Drops the answer of a list request that a newer one has replaced. */
  private generation = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => clearTimeout(this.searchTimer));
  }

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    const generation = ++this.generation;
    // Anything but the skeleton is on screen and stays while it is read again.
    const keep = !this.loading();
    this.refreshing.set(true);
    // Reloading keeps the old rows on screen (frontend.md「載入中」).
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      const reading = this.users.list({
        query: this.query(),
        role: this.roleFilter(),
        suspendedOnly: this.suspendedOnly(),
        limit: PAGE_SIZE,
        offset: 0,
      });
      const page = await (keep ? this.busy.reread(reading) : reading);
      if (generation !== this.generation) return;
      this.rows.set(page.users);
      this.total.set(page.total);
    } catch (err) {
      if (generation !== this.generation) return;
      this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) {
        this.loading.set(false);
        this.refreshing.set(false);
      }
    }
  }

  protected async loadMore(): Promise<void> {
    // The offset is the number of rows shown; while the first page is being read again it is stale.
    if (this.refreshing()) return;
    const generation = this.generation;
    this.moreError.set('');
    this.loadingMore.set(true);
    try {
      const page = await this.users.list({
        query: this.query(),
        role: this.roleFilter(),
        suspendedOnly: this.suspendedOnly(),
        limit: PAGE_SIZE,
        offset: this.rows().length,
      });
      if (generation !== this.generation) return;
      // Never list one user twice, whatever the server's paging did meanwhile.
      this.rows.update((rows) => {
        const shown = new Set(rows.map((r) => r.id));
        return [...rows, ...page.users.filter((u) => !shown.has(u.id))];
      });
      this.total.set(page.total);
    } catch (err) {
      if (generation === this.generation) this.moreError.set(rpcErrorText(err));
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected onSearch(value: string): void {
    this.query.set(value.trim());
    clearTimeout(this.searchTimer);
    this.searchTimer = setTimeout(() => void this.load(), SEARCH_DELAY_MS);
  }

  /** A role, or 已停權, replaces the one before: the list call takes the same arguments as ever. */
  protected pick(value: UserFilter): void {
    this.suspendedOnly.set(value === 'suspended');
    this.roleFilter.set(typeof value === 'number' ? value : UserRole.UNSPECIFIED);
    void this.load();
  }

  protected clearFilters(): void {
    clearTimeout(this.searchTimer);
    this.query.set('');
    this.roleFilter.set(UserRole.UNSPECIFIED);
    this.suspendedOnly.set(false);
    void this.load();
  }

  protected isSelf(user: AdminUser): boolean {
    return user.id === this.selfId();
  }

  protected suspended(user: AdminUser): boolean {
    return !!user.suspendedAt;
  }

  /** The quiet line under the name: Email, login methods, join date. */
  protected account(user: AdminUser): string {
    const providers = providersText(user.linkedProviders);
    const joined = user.createdAt ? formatDate(timestampDate(user.createdAt)) : '';
    return [user.email, providers === '—' ? '' : providers, joined && `${joined} 加入`]
      .filter(Boolean)
      .join('，');
  }

  protected readonly activity = activityText;

  protected hasActivity(user: AdminUser): boolean {
    return activityText(user) !== NO_ACTIVITY;
  }

  /** The select changed: ask first, and put the old value back unless it went through. */
  protected changeRole(user: AdminUser, select: HTMLSelectElement): void {
    const role = Number(select.value) as UserRole;
    if (role === user.role) return;
    const putBack = () => (select.value = String(user.role));
    if (this.isSelf(user)) putBack();
    else this.askRole(user, role, putBack);
  }

  private askRole(user: AdminUser, role: UserRole, onCancel?: () => void): void {
    const ref = this.dialogs.open(UiConfirmDialog, {
      data: {
        title: `把「${user.displayName}」改為${roleLabel(role)}？`,
        body: this.roleConsequence(role),
        action: `改為${roleLabel(role)}`,
        run: async () => {
          try {
            this.replace(user, await this.users.updateRole(user.id, role));
          } catch (err) {
            throw new Error(changeErrorText(err), { cause: err });
          }
        },
      },
    });
    ref.closed.subscribe((done) => {
      if (done !== true) onCancel?.();
    });
  }

  protected toggleSuspended(user: AdminUser): void {
    if (this.isSelf(user)) return;
    const suspend = !this.suspended(user);
    this.dialogs.open(UiConfirmDialog, {
      data: {
        title: suspend ? `停權「${user.displayName}」？` : `解除「${user.displayName}」的停權？`,
        body: suspend
          ? '對方會立刻被登出、無法再登入與操作；既有的訂單與報名保留。隨時可以解除。'
          : '對方可以再次登入與操作。',
        action: suspend ? '停權' : '解除停權',
        run: async () => {
          try {
            this.replace(user, await this.users.setSuspended(user.id, suspend));
          } catch (err) {
            throw new Error(changeErrorText(err), { cause: err });
          }
        },
      },
    });
  }

  private roleConsequence(role: UserRole): string {
    switch (role) {
      case UserRole.SYSADMIN:
        return '對方可以管理所有使用者、團購與活動。';
      case UserRole.ORGANIZER:
        return '對方可以開新的團購與活動。';
      default:
        return '對方不能再開新的團購與活動，已經在經營的不受影響。';
    }
  }

  /** Whether a user belongs in the list under the role and status filters (the search cannot change). */
  private matchesFilters(user: AdminUser): boolean {
    const role = this.roleFilter();
    if (role !== UserRole.UNSPECIFIED && user.role !== role) return false;
    return !this.suspendedOnly() || this.suspended(user);
  }

  /**
   * Puts the saved user into the list. With no answer, or when the user left
   * the filtered set, reads the list again from the first page: the count and
   * the paging offset (the rows shown) then match the server.
   */
  private replace(old: AdminUser, saved: AdminUser | undefined): void {
    if (!saved || !this.matchesFilters(saved)) {
      void this.load();
      return;
    }
    this.rows.update((rows) => rows.map((r) => (r.id === old.id ? saved : r)));
  }
}
