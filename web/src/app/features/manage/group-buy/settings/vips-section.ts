import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  type OnInit,
  output,
  signal,
} from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { Code } from '@connectrpc/connect';
import { LifecycleStatus, type UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import type { GroupBuy } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService, type ListedVip } from '../../../../core/groupbuy/groupbuy.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { isAboveZero, parseRate } from '../../../../shared/utils/amount';
import { rpcServerText } from '../../../../shared/utils/rpc-error';
import { FavoritesDialogComponent, type FavoritesDialogData } from './favorites-dialog';

/** Codes whose server messages are meant for the person at the screen. */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument, Code.NotFound, Code.ResourceExhausted];

const NO_SUCH_USER = '找不到這位使用者，請確認 ID 是否完整';

/**
 * VIP 匯率與 VIP 名單 on the settings page of a group buy (VP-07). The creator
 * edits; a manager only reads; nothing is edited on an archived group buy.
 * Everything here is sent on its own, not with the page's 儲存.
 */
@Component({
  selector: 'app-vips-section',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiField, UiIcon, UiInput],
  template: `
    <p class="hint">名單上的人用 VIP 匯率算價格，其他成員看不到。{{ note() }}</p>

    @if (editable()) {
      <div class="adds">
        <div class="field-row">
          <ui-field label="VIP 匯率（空白是不設）" [error]="rateError()">
            <input
              uiInput
              inputmode="decimal"
              autocomplete="off"
              data-testid="vip-rate"
              [formControl]="rate"
              (keydown.enter)="$event.preventDefault(); saveRate()"
            />
          </ui-field>
          <button
            uiButton="secondary"
            type="button"
            [submitting]="savingRate()"
            (click)="saveRate()"
          >
            儲存 VIP 匯率
          </button>
        </div>
      </div>
    } @else {
      <p data-testid="vip-rate-text">VIP 匯率：{{ groupBuy().vipExchangeRate || '沒有設定' }}</p>
    }

    @if (failed()) {
      <div class="favs-failed" role="alert">
        <span>VIP 名單讀取失敗</span>
        <button uiButton="secondary" type="button" (click)="load()">再試一次</button>
      </div>
    } @else if (vips().length > 0) {
      <div class="list">
        <ul class="people" aria-label="VIP 名單">
          @for (user of vips(); track user.id) {
            <li class="person" data-testid="vip-row">
              <span class="who"
                ><strong>{{ user.displayName }}</strong></span
              >
              @if (editable() && !user.deleted) {
                <span class="acts">
                  <button
                    type="button"
                    class="star"
                    [class.star--on]="favoriteIds().has(user.id)"
                    [attr.aria-pressed]="favoriteIds().has(user.id)"
                    [attr.aria-label]="'把 ' + user.displayName + ' 記進常用 VIP'"
                    [disabled]="busy() === user.id"
                    (click)="toggleFavorite(user)"
                  >
                    <ui-icon
                      [name]="favoriteIds().has(user.id) ? 'star-filled' : 'star'"
                      [size]="22"
                    />
                  </button>
                  <button uiButton="text-danger" type="button" (click)="remove(user)">移除</button>
                </span>
              }
            </li>
          }
        </ul>
      </div>
      @if (starred()) {
        <p class="hint" data-testid="star-hint">按星星記成常用 VIP，開新團購時會自動帶入。</p>
      }
    } @else if (loaded()) {
      <p class="hint">還沒有 VIP。</p>
    }

    @if (editable()) {
      <p class="hint">對方在「個人」頁看得到自己的使用者 ID。</p>
      <div class="adds">
        <div class="field-row">
          <ui-field label="加入 VIP（使用者 ID）" [error]="addError()">
            <input
              uiInput
              autocomplete="off"
              data-testid="vip-user-id"
              [formControl]="userId"
              (keydown.enter)="$event.preventDefault(); add()"
            />
          </ui-field>
          <button uiButton="secondary" type="button" [submitting]="adding()" (click)="add()">
            加入
          </button>
        </div>
        @if (favorites().length > 0) {
          <button uiButton="secondary" type="button" (click)="addFromFavorites()">
            從常用 VIP 加入
          </button>
        }
      </div>
    }

    @if (error()) {
      <p class="error" role="alert">{{ error() }}</p>
    }
  `,
  styleUrl: './managers-section.css',
})
export class VipsSectionComponent implements OnInit {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly favoritesApi = inject(FavoritesService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  readonly groupBuy = input.required<GroupBuy>();
  /** Read GetGroupBuy again (the VIP rate changed). */
  readonly changed = output<void>();
  /** How many are on the list after a read of it, or that the read failed. */
  readonly listed = output<number | 'failed'>();

  protected readonly editable = computed(
    () => this.groupBuy().isCreator && this.groupBuy().effectiveStatus !== LifecycleStatus.ARCHIVED,
  );
  /** After the first sentence: what a change does, or why this reader can make none. */
  protected readonly note = computed(() => {
    if (this.editable()) {
      return '改了之後，逐項定價的已下單明細單價不變（要套用請在「費用與獲利」重新計價），整單結算的訂單金額會跟著改。';
    }
    return this.groupBuy().isCreator
      ? '已封存。要再修改就先在「狀態與截止」還原成已截止。'
      : 'VIP 匯率與名單只有創建者能改。';
  });
  protected readonly vips = signal<ListedVip[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly favorites = signal<UserRef[]>([]);
  /** Whether the list draws a star for this reader. */
  protected readonly starred = computed(
    () => this.editable() && this.vips().some((u) => !u.deleted),
  );
  protected readonly favoriteIds = computed(() => new Set(this.favorites().map((u) => u.id)));

  protected readonly rate = new FormControl('', { nonNullable: true });
  protected readonly rateError = signal('');
  protected readonly savingRate = signal(false);
  protected readonly userId = new FormControl('', { nonNullable: true });
  protected readonly addError = signal('');
  protected readonly adding = signal(false);
  protected readonly busy = signal('');
  protected readonly error = signal('');

  private readonly storedRate = computed(() => this.groupBuy().vipExchangeRate);

  constructor() {
    effect(() => this.rate.reset(this.storedRate()));
  }

  ngOnInit(): void {
    void this.load();
    if (this.editable()) void this.loadFavorites();
  }

  protected async load(): Promise<void> {
    this.failed.set(false);
    try {
      this.vips.set(await this.groupBuys.listVips(this.groupBuy().id));
      this.loaded.set(true);
      this.listed.emit(this.vips().length);
    } catch {
      this.failed.set(true);
      this.listed.emit('failed');
    }
  }

  private async loadFavorites(): Promise<void> {
    try {
      this.favorites.set(await this.favoritesApi.listVips());
    } catch (err) {
      this.error.set(rpcServerText(err, SAY));
    }
  }

  protected async saveRate(): Promise<void> {
    if (this.savingRate()) return;
    const typed = this.rate.value.trim();
    const parsed = typed === '' ? '' : parseRate(typed);
    if (parsed === null || (parsed !== '' && !isAboveZero(parsed))) {
      this.rateError.set('VIP 匯率要是大於 0 的數字，整數最多 6 位、小數最多 6 位');
      return;
    }
    this.rateError.set('');
    this.error.set('');
    this.savingRate.set(true);
    try {
      await this.groupBuys.setVipRate(this.groupBuy().id, parsed);
      this.toast.show(parsed === '' ? '已清掉 VIP 匯率' : '已儲存 VIP 匯率');
      this.changed.emit();
    } catch (err) {
      this.rateError.set(rpcServerText(err, SAY));
    } finally {
      this.savingRate.set(false);
    }
  }

  protected async add(): Promise<void> {
    if (this.adding()) return;
    const id = this.userId.value.trim().toLowerCase();
    if (!id) {
      this.addError.set('請貼上使用者 ID');
      return;
    }
    this.addError.set('');
    this.adding.set(true);
    try {
      await this.groupBuys.addVip(this.groupBuy().id, id);
      this.userId.reset('');
      this.toast.show('已加入 VIP');
      await this.load();
    } catch (err) {
      this.addError.set(
        rpcServerText(err, [Code.FailedPrecondition], {
          [Code.NotFound]: NO_SUCH_USER,
          [Code.InvalidArgument]: NO_SUCH_USER,
        }),
      );
    } finally {
      this.adding.set(false);
    }
  }

  protected remove(user: UserRef): void {
    const data: UiConfirmData = {
      title: `移除 ${user.displayName}？`,
      body: '移除後他之後加訂的商品用一般價；整單結算的訂單金額會立刻改用一般匯率。',
      action: '移除',
      run: async () => {
        try {
          await this.groupBuys.removeVip(this.groupBuy().id, user.id);
        } catch (err) {
          throw new Error(rpcServerText(err, SAY), { cause: err });
        }
      },
    };
    this.dialog
      .open(UiConfirmDialog, { data })
      .closed.subscribe((done) => done && void this.load());
  }

  protected async toggleFavorite(user: UserRef): Promise<void> {
    this.error.set('');
    this.busy.set(user.id);
    try {
      if (this.favoriteIds().has(user.id)) await this.favoritesApi.removeVip(user.id);
      else await this.favoritesApi.addVip(user.id);
      await this.loadFavorites();
    } catch (err) {
      this.error.set(rpcServerText(err, SAY));
    } finally {
      this.busy.set('');
    }
  }

  protected addFromFavorites(): void {
    const say = async (call: Promise<void>) => {
      try {
        await call;
      } catch (err) {
        throw new Error(rpcServerText(err, SAY), { cause: err });
      }
    };
    const data: FavoritesDialogData = {
      favorites: this.favorites(),
      alreadyIn: new Set(this.vips().map((u) => u.id)),
      noun: '這一團',
      words: {
        title: '從常用 VIP 加入',
        already: '已經是這一團的 VIP',
        warn: '勾選的人會用 VIP 匯率算價格。',
      },
      add: (ids) => say(this.groupBuys.addVipsFromFavorites(this.groupBuy().id, ids)),
      removeFavorite: async (id) => {
        await say(this.favoritesApi.removeVip(id));
        await this.loadFavorites();
      },
    };
    this.dialog
      .open(FavoritesDialogComponent, { data, size: 'form', sheetOnPhone: true })
      .closed.subscribe((done) => done && void this.load());
  }
}
