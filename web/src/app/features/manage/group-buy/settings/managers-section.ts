import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code } from '@connectrpc/connect';
import type { ManagerInvite, UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import type { Event } from '../../../../core/api/gen/buygo/v1/event_pb';
import type { GroupBuy } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../../../core/auth/auth.service';
import { EventService } from '../../../../core/event/event.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { rpcServerText } from '../../../../shared/utils/rpc-error';
import { formatShortDate } from '../../../../shared/utils/local-time';
import { FavoritesDialogComponent, type FavoritesDialogData } from './favorites-dialog';
import { TransferDialogComponent, type TransferDialogData } from './transfer-dialog';

/** Codes whose server messages are meant for the person at the screen. */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument, Code.NotFound, Code.ResourceExhausted];

/** The managers of a group buy or of an event, and the RPCs that change them. */
interface Managed {
  id: string;
  isCreator: boolean;
  creator?: UserRef;
  managers: UserRef[];
  invites: ManagerInvite[];
  /** 「這一團」 or 「這個活動」. */
  noun: string;
  createInvite: () => Promise<{ invite?: ManagerInvite; token: string }>;
  revokeInvite: (inviteId: string) => Promise<void>;
  removeManager: (userId: string) => Promise<void>;
  addFromFavorites: (userIds: string[]) => Promise<unknown>;
  transfer: (userId: string) => Promise<unknown>;
}

interface InviteRow {
  id: string;
  text: string;
  usable: boolean;
}

/** A link revoked here, and the place it had in the list. */
interface Revoked {
  row: InviteRow;
  index: number;
}

/**
 * 創建者與管理員 on the settings page of a group buy or an event; give it exactly one of `groupBuy` and `event`. Adding and removing managers, invites and
 * transfer are the creator's (GB-09); a manager may only leave (FM-04). The
 * star is shown only to the real creator, not to a sysadmin standing in.
 */
@Component({
  selector: 'app-managers-section',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiIcon, UiTag],
  templateUrl: './managers-section.html',
  styleUrl: './managers-section.css',
})
export class ManagersSectionComponent {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly events = inject(EventService);
  private readonly favoritesApi = inject(FavoritesService);
  private readonly auth = inject(AuthService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly router = inject(Router);
  private readonly origin = inject(DOCUMENT).location.origin;

  readonly groupBuy = input<GroupBuy>();
  readonly event = input<Event>();
  readonly favorites = input.required<UserRef[]>();
  /** The list could not be read: who is on it is unknown. */
  readonly favoritesFailed = input(false);
  /** Read GetGroupBuy again (managers or invites changed). */
  readonly changed = output<void>();
  /** Read ListFavoriteManagers again. */
  readonly favoritesChanged = output<void>();
  /** I am no longer a manager; the page is about to be left. */
  readonly left = output<void>();

  protected readonly thing = computed<Managed>(() => {
    const gb = this.groupBuy();
    if (gb) {
      return {
        ...gb,
        noun: '這一團',
        createInvite: () => this.groupBuys.createManagerInvite(gb.id),
        revokeInvite: (inviteId) => this.groupBuys.revokeManagerInvite(inviteId),
        removeManager: (userId) => this.groupBuys.removeManager(gb.id, userId),
        addFromFavorites: (ids) => this.groupBuys.addManagersFromFavorites(gb.id, ids),
        transfer: (userId) => this.groupBuys.transferGroupBuy(gb.id, userId),
      };
    }
    const ev = this.event();
    if (!ev) throw new Error('app-managers-section needs a group buy or an event');
    return {
      ...ev,
      noun: '這個活動',
      createInvite: () => this.events.createManagerInvite(ev.id),
      revokeInvite: (inviteId) => this.events.revokeManagerInvite(inviteId),
      removeManager: (userId) => this.events.removeManager(ev.id, userId),
      addFromFavorites: (ids) => this.events.addManagersFromFavorites(ev.id, ids),
      transfer: (userId) => this.events.transferEvent(ev.id, userId),
    };
  });
  protected readonly meId = computed(() => this.auth.user()?.id ?? '');
  protected readonly isCreator = computed(() => this.thing().isCreator);
  protected readonly isRealCreator = computed(
    () => !!this.meId() && this.thing().creator?.id === this.meId(),
  );
  protected readonly favoriteIds = computed(() => new Set(this.favorites().map((u) => u.id)));
  protected readonly creatingInvite = signal(false);
  protected readonly busy = signal('');
  protected readonly error = signal('');
  /** The link made just now: its secret is shown this once. */
  protected readonly newInvite = signal<{ id: string; url: string } | null>(null);

  /**
   * Links revoked here. The server stops listing them, so they are put back
   * where they were, saying 已撤銷 with no button: the next link must not
   * move up under a second click. They go when the page is left or reloaded.
   */
  private readonly revoked = signal<readonly Revoked[]>([]);

  protected readonly invites = computed<InviteRow[]>(() => {
    const now = new Date();
    const gone = this.revoked();
    const rows = this.thing()
      .invites.filter((inv) => !gone.some((r) => r.row.id === inv.id))
      .map((inv) => inviteRow(inv, now));
    for (const r of [...gone].sort((a, b) => a.index - b.index)) {
      rows.splice(Math.min(r.index, rows.length), 0, r.row);
    }
    return rows;
  });
  /** A revoke is in flight: every 撤銷 is off until it answers. */
  protected readonly revoking = computed(() => this.busy().startsWith('revoke:'));

  protected readonly explanation = computed(() => {
    if (!this.isCreator()) {
      return `管理員不能增減別的管理員，但可以自己退出。退出後就看不到${this.thing().noun}的管理頁。`;
    }
    const rest =
      '把邀請連結傳給對方，他登入後打開、按接受，就成為管理員。管理員不能增減管理員、封存、刪除或轉移，但可以自己退出。';
    return this.isRealCreator()
      ? `點星號把管理員記進常用名單，下次開新的團購或活動可以直接勾選。${rest}`
      : rest;
  });

  /** 「Mia（你）」 on the caller's own row. */
  protected nameOf(user: UserRef): string {
    return user.id === this.meId() ? `${user.displayName}（你）` : user.displayName;
  }

  protected async createInvite(): Promise<void> {
    this.error.set('');
    this.creatingInvite.set(true);
    try {
      const res = await this.thing().createInvite();
      this.newInvite.set({ id: res.invite?.id ?? '', url: `${this.origin}/invite/${res.token}` });
      this.changed.emit();
    } catch (err) {
      this.error.set(rpcServerText(err, SAY));
    } finally {
      this.creatingInvite.set(false);
    }
  }

  protected async copy(url: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(url);
      this.toast.show('已複製');
    } catch {
      this.error.set('沒辦法複製，請自己選取連結');
    }
  }

  protected async revoke(invite: InviteRow): Promise<void> {
    if (this.revoking() || !invite.usable) return;
    const index = this.invites().findIndex((r) => r.id === invite.id);
    this.error.set('');
    this.busy.set(`revoke:${invite.id}`);
    try {
      await this.thing().revokeInvite(invite.id);
      const row = { id: invite.id, text: '邀請連結 · 已撤銷', usable: false };
      this.revoked.update((list) => [...list, { row, index }]);
      if (this.newInvite()?.id === invite.id) this.newInvite.set(null);
      this.changed.emit();
    } catch (err) {
      this.error.set(rpcServerText(err, SAY));
    } finally {
      this.busy.set('');
    }
  }

  protected async toggleFavorite(user: UserRef): Promise<void> {
    this.error.set('');
    this.busy.set(`star:${user.id}`);
    try {
      if (this.favoriteIds().has(user.id)) await this.favoritesApi.remove(user.id);
      else await this.favoritesApi.add(user.id);
      this.favoritesChanged.emit();
    } catch (err) {
      this.error.set(rpcServerText(err, SAY));
    } finally {
      this.busy.set('');
    }
  }

  protected removeManager(user: UserRef): void {
    const data: UiConfirmData = {
      title: `移除 ${user.displayName}？`,
      body: `移除後他就看不到${this.thing().noun}的管理頁；要再加回來得重新邀請，或從常用管理員加入。`,
      action: '移除',
      run: () => this.say(this.thing().removeManager(user.id)),
    };
    this.dialog
      .open(UiConfirmDialog, { data })
      .closed.subscribe((done) => done && this.changed.emit());
  }

  protected leave(): void {
    const data: UiConfirmData = {
      title: '退出管理？',
      body: `退出後就看不到${this.thing().noun}的管理頁。要回來得請創建者再加你。`,
      action: '退出管理',
      run: () => this.say(this.thing().removeManager(this.meId())),
    };
    this.dialog.open(UiConfirmDialog, { data }).closed.subscribe((done) => {
      if (done) void this.afterLeaving();
    });
  }

  /** GetMe again: still running something → /manage, otherwise home (the /manage guard would refuse). */
  private async afterLeaving(): Promise<void> {
    this.left.emit();
    await this.auth.refresh();
    this.toast.show('已退出管理');
    await this.router.navigateByUrl(this.auth.user()?.managesAnything ? '/manage' : '/');
  }

  protected addFromFavorites(): void {
    const gb = this.thing();
    const data: FavoritesDialogData = {
      favorites: this.favorites(),
      alreadyIn: new Set([gb.creator?.id ?? '', ...gb.managers.map((m) => m.id)]),
      noun: gb.noun,
      add: (ids) => this.say(gb.addFromFavorites(ids)),
      removeFavorite: async (id) => {
        await this.say(this.favoritesApi.remove(id));
        this.favoritesChanged.emit();
      },
    };
    this.dialog
      .open(FavoritesDialogComponent, { data, size: 'form', sheetOnPhone: true })
      .closed.subscribe((done) => done && this.changed.emit());
  }

  protected transfer(): void {
    const data: TransferDialogData = {
      lookup: async (id) => {
        const user = await this.say(this.favoritesApi.lookupUser(id), {
          [Code.NotFound]: '找不到這位使用者',
          [Code.InvalidArgument]: '找不到這位使用者',
        });
        if (!user) throw new Error('找不到這位使用者');
        return user;
      },
      run: (id) => this.say(this.thing().transfer(id)),
    };
    this.dialog
      .open(TransferDialogComponent, { data, size: 'form', sheetOnPhone: true })
      .closed.subscribe((done) => {
        if (!done) return;
        this.toast.show('已轉移');
        this.changed.emit();
      });
  }

  /** Runs an RPC for a dialog, turning its failure into an Error whose message is the sentence to show. */
  private async say<T>(call: Promise<T>, byCode: Partial<Record<Code, string>> = {}): Promise<T> {
    try {
      return await call;
    } catch (err) {
      throw new Error(rpcServerText(err, Object.keys(byCode).length ? [] : SAY, byCode), {
        cause: err,
      });
    }
  }
}

/** 「邀請連結 · 11/22 到期 · 尚未被使用」 or 「邀請連結 · Mia 已使用」. */
export function inviteRow(inv: ManagerInvite, now: Date): InviteRow {
  if (inv.usedAt) {
    const who = inv.usedBy?.displayName || '有人';
    return {
      id: inv.id,
      text: `邀請連結 · ${who} 在 ${formatShortDate(timestampDate(inv.usedAt), now)} 用過了`,
      usable: false,
    };
  }
  const expires = inv.expiresAt ? timestampDate(inv.expiresAt) : undefined;
  return {
    id: inv.id,
    text: `邀請連結 · ${expires ? `${formatShortDate(expires, now)} 到期` : '沒有期限'} · 尚未被使用`,
    usable: true,
  };
}
