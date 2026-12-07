import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  OnInit,
  signal,
  viewChild,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { type AccessToken } from '../../../core/api/gen/buygo/v1/user_pb';
import { AccountService } from '../../../core/user/account.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiConfirmDialog } from '../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { rpcErrorText } from '../../../shared/utils/rpc-error';
import { formatTaipeiShortDate } from '../../../shared/utils/taipei-time';

const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_NAME = 50;

/** Validity choices of the board (the backend allows up to one year). */
const LIFETIMES: readonly { days: number; label: string }[] = [
  { days: 7, label: '7 天' },
  { days: 30, label: '30 天' },
  { days: 90, label: '90 天' },
];

interface TokenRow {
  id: string;
  name: string;
  /** 「10/02 建立 · 12/31 到期 · 昨天用過」 */
  detail: string;
  /** Revoked or expired: nothing to revoke any more. */
  inactive: boolean;
}

/**
 * /me/tokens (board `Tokens`): list, create, revoke. The plaintext of a new
 * token lives only in this component's memory: it is shown once, with a copy
 * button, and is gone when the user leaves (or creates another).
 */
@Component({
  selector: 'app-tokens',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    UiButton,
    UiField,
    UiInput,
    UiIcon,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
  ],
  templateUrl: './tokens.component.html',
  styleUrl: './tokens.component.css',
})
export class TokensComponent implements OnInit {
  private readonly account = inject(AccountService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  protected readonly lifetimes = LIFETIMES;
  protected readonly tokens = signal<AccessToken[]>([]);
  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  /** The time the list was read, for 「昨天」-style wording and the year of a date. */
  private readonly readAt = signal(new Date());

  protected readonly form = new FormGroup({
    name: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(MAX_NAME)],
    }),
    days: new FormControl(LIFETIMES[1].days, { nonNullable: true }),
  });
  protected readonly creating = signal(false);
  protected readonly createError = signal('');
  /** The one-time secret of the token just made, and that token's name. */
  protected readonly fresh = signal<{ name: string; plaintext: string } | null>(null);

  private readonly nameInput = viewChild<ElementRef<HTMLInputElement>>('nameInput');

  protected readonly rows = computed<TokenRow[]>(() => {
    const now = this.readAt();
    return this.tokens().map((t) => this.toRow(t, now));
  });

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    // Reloading keeps the old list on screen (frontend.md「載入中」).
    this.loadFailed.set(null);
    try {
      this.tokens.set(await this.account.listAccessTokens());
      this.readAt.set(new Date());
    } catch (err) {
      this.loadFailed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
    } finally {
      this.loading.set(false);
    }
  }

  protected nameError(): string {
    const c = this.form.controls.name;
    if (!c.touched || c.valid) return '';
    return c.hasError('required') ? '請輸入名稱' : `名稱最多 ${MAX_NAME} 個字`;
  }

  protected async create(): Promise<void> {
    const name = this.form.controls.name;
    name.markAsTouched();
    name.setValue(name.value.trim());
    if (name.invalid) {
      this.nameInput()?.nativeElement.focus();
      return;
    }
    this.createError.set('');
    this.creating.set(true);
    try {
      const expiresAt = new Date(Date.now() + this.form.controls.days.value * DAY_MS);
      const res = await this.account.createAccessToken(name.value, expiresAt);
      this.fresh.set({ name: res.token?.name ?? name.value, plaintext: res.plaintext });
      this.form.controls.name.reset('');
      await this.load();
    } catch (err) {
      this.createError.set(
        rpcErrorText(err, {
          [Code.InvalidArgument]: '名稱或有效期限不符合規定，請檢查後再試一次',
          [Code.PermissionDenied]: '你沒有產生權杖的權限',
        }),
      );
    } finally {
      this.creating.set(false);
    }
  }

  protected async copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.fresh()?.plaintext ?? '');
      this.toast.show('已複製');
    } catch {
      this.toast.error('無法複製，請手動選取');
    }
  }

  protected revoke(row: TokenRow): void {
    this.dialogs.open(UiConfirmDialog, {
      data: {
        title: '撤銷這個權杖？',
        body: `用「${row.name}」的程式會立刻失去存取，無法復原。`,
        action: '撤銷',
        run: async () => {
          try {
            await this.account.revokeAccessToken(row.id);
          } catch (err) {
            throw new Error(rpcErrorText(err), { cause: err });
          }
          await this.load();
        },
      },
    });
  }

  private toRow(t: AccessToken, now: Date): TokenRow {
    const day = (ts: AccessToken['createdAt']): string =>
      ts ? formatTaipeiShortDate(timestampDate(ts), now) : '';
    const created = `${day(t.createdAt)} 建立`;
    if (t.revokedAt) {
      return {
        id: t.id,
        name: t.name,
        detail: `${created} · 已於 ${day(t.revokedAt)} 撤銷`,
        inactive: true,
      };
    }
    if (t.expiresAt && timestampDate(t.expiresAt) <= now) {
      return {
        id: t.id,
        name: t.name,
        detail: `${created} · 已於 ${day(t.expiresAt)} 到期`,
        inactive: true,
      };
    }
    const used = t.lastUsedAt ? `${day(t.lastUsedAt)} 用過` : '尚未使用';
    return {
      id: t.id,
      name: t.name,
      detail: `${created} · ${day(t.expiresAt)} 到期 · ${used}`,
      inactive: false,
    };
  }
}
