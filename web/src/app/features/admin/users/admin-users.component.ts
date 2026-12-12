import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';
import { AuthService } from '../../../core/auth/auth.service';
import { type AdminUser, UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { AdminUsersService } from '../../../core/user/admin-users.service';
import { AdminHeaderComponent } from '../admin-header.component';
import { UiButton } from '../../../shared/ui/button/button';
import { UiConfirmDialog } from '../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../shared/ui/tag/tag';
import { rpcErrorText } from '../../../shared/utils/rpc-error';

export const PAGE_SIZE = 20;
const SEARCH_DELAY_MS = 300;

/** Role names of GLOSSARY.md, in the order of the board's select. */
export const ROLE_OPTIONS: readonly { value: UserRole; label: string }[] = [
  { value: UserRole.USER, label: '使用者' },
  { value: UserRole.ORGANIZER, label: '主辦人' },
  { value: UserRole.SYSADMIN, label: '系統管理員' },
];

export function roleLabel(role: UserRole): string {
  return ROLE_OPTIONS.find((o) => o.value === role)?.label ?? '使用者';
}

/** The sentence for a failed role change or suspension (shown inside the confirm dialog). */
export function changeErrorText(err: unknown): string {
  return rpcErrorText(err, {
    [Code.FailedPrecondition]: '不能變更自己的角色或停權狀態',
    [Code.PermissionDenied]: '只有系統管理員可以這樣做',
    [Code.NotFound]: '找不到這位使用者，請重新整理列表',
  });
}

/**
 * /admin/users, the small version of board `AdminUsers` (the full one is
 * stage 6): search, filter by role, change a role, suspend or restore. Both
 * changes ask for confirmation; a failure shows in the dialog.
 */
@Component({
  selector: 'app-admin-users',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    AdminHeaderComponent,
    UiButton,
    UiField,
    UiIcon,
    UiInput,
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

  protected readonly roleOptions = ROLE_OPTIONS;
  protected readonly roleLabel = roleLabel;
  protected readonly rows = signal<AdminUser[]>([]);
  protected readonly total = signal(0);
  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly moreError = signal('');
  protected readonly query = signal('');
  protected readonly roleFilter = signal<UserRole>(UserRole.UNSPECIFIED);
  protected readonly filtered = computed(
    () => this.query() !== '' || this.roleFilter() !== UserRole.UNSPECIFIED,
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
    // Reloading keeps the old rows on screen (frontend.md「載入中」).
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      const page = await this.users.list({
        query: this.query(),
        role: this.roleFilter(),
        limit: PAGE_SIZE,
        offset: 0,
      });
      if (generation !== this.generation) return;
      this.rows.set(page.users);
      this.total.set(page.total);
    } catch (err) {
      if (generation !== this.generation) return;
      this.loadFailed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
    } finally {
      if (generation === this.generation) this.loading.set(false);
    }
  }

  protected async loadMore(): Promise<void> {
    const generation = this.generation;
    this.moreError.set('');
    this.loadingMore.set(true);
    try {
      const page = await this.users.list({
        query: this.query(),
        role: this.roleFilter(),
        limit: PAGE_SIZE,
        offset: this.rows().length,
      });
      if (generation !== this.generation) return;
      this.rows.update((rows) => [...rows, ...page.users]);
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

  protected onRoleFilter(value: string): void {
    this.roleFilter.set(Number(value) as UserRole);
    void this.load();
  }

  protected clearFilters(): void {
    this.query.set('');
    this.roleFilter.set(UserRole.UNSPECIFIED);
    void this.load();
  }

  protected isSelf(user: AdminUser): boolean {
    return user.id === this.selfId();
  }

  protected suspended(user: AdminUser): boolean {
    return !!user.suspendedAt;
  }

  /** The select changed: ask first, and put the old value back unless it went through. */
  protected changeRole(user: AdminUser, select: HTMLSelectElement): void {
    const role = Number(select.value) as UserRole;
    if (role === user.role) return;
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
      if (done !== true) select.value = String(user.role);
    });
  }

  protected toggleSuspended(user: AdminUser): void {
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

  /** Puts the saved user into the list; with no answer, reads the list again. */
  private replace(old: AdminUser, saved: AdminUser | undefined): void {
    if (!saved) {
      void this.load();
      return;
    }
    this.rows.update((rows) => rows.map((r) => (r.id === old.id ? saved : r)));
  }
}
