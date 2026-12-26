import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Code } from '@connectrpc/connect';
import { takeAuthError } from '../../core/auth/auth-error';
import { AuthService } from '../../core/auth/auth.service';
import { LoginOptionsService, type LoginOptions } from '../../core/auth/login-options.service';
import {
  LOGIN_PROVIDERS,
  providerLabel,
  type LoginProviderName,
} from '../../core/auth/login-providers';
import { ContactPlatform } from '../../core/api/gen/buygo/v1/common_pb';
import { LoginProvider, UserRole } from '../../core/api/gen/buygo/v1/user_pb';
import { Theme, type ThemeChoice } from '../../core/layout/theme';
import { AccountService } from '../../core/user/account.service';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { UiCopy } from '../../shared/ui/copy/copy';
import { UiFold } from '../../shared/ui/fold/fold';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiRow } from '../../shared/ui/row/row';
import { UiSegmented, type UiSegment } from '../../shared/ui/segmented/segmented';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { formatDate } from '../../shared/utils/local-time';
import { rpcErrorText } from '../../shared/utils/rpc-error';
import { NotificationSettingsComponent } from './notifications/notification-settings.component';

const ROLE_LABELS: Partial<Record<UserRole, string>> = {
  [UserRole.USER]: '使用者',
  [UserRole.ORGANIZER]: '主辦人',
  [UserRole.SYSADMIN]: '系統管理員',
};

/** `<option>` values for the contact platform; 未設定 clears the default contact. */
const PLATFORM_OPTIONS: readonly { value: ContactPlatform; label: string }[] = [
  { value: ContactPlatform.UNSPECIFIED, label: '未設定' },
  { value: ContactPlatform.LINE, label: 'LINE' },
  { value: ContactPlatform.DISCORD, label: 'Discord' },
  { value: ContactPlatform.PLURK, label: 'Plurk' },
  { value: ContactPlatform.OTHER, label: '其他' },
];

/** 外觀: which colour set this device shows (core/layout/theme.ts). */
const LOOK_OPTIONS: readonly UiSegment<ThemeChoice>[] = [
  { value: 'system', label: '跟隨系統' },
  { value: 'light', label: '淺色' },
  { value: 'dark', label: '深色' },
];

const MAX_NAME = 50;
const MAX_HANDLE = 100;

interface LoginMethodRow {
  key: string;
  label: string;
  provider: LoginProvider;
  /** Set for the three real methods; absent for the development fake login. */
  name: LoginProviderName | null;
  linked: boolean;
  canUnlink: boolean;
}

/**
 * /me: display name, the copyable user ID, login methods,
 * default contact, and the way on to orders, 我經營的, 存取權杖 and 刪除我的資料. Shows the
 * `?error=` explanation of a failed link on top.
 */
@Component({
  selector: 'app-profile',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NotificationSettingsComponent,
    ReactiveFormsModule,
    RouterLink,
    UiAlert,
    UiButton,
    UiCopy,
    UiField,
    UiFold,
    UiInput,
    UiPage,
    UiPageHeader,
    UiRow,
    UiSegmented,
    UiSheet,
  ],
  templateUrl: './profile.component.html',
  styleUrl: './profile.component.css',
})
export class ProfileComponent {
  private readonly auth = inject(AuthService);
  private readonly account = inject(AccountService);
  private readonly loginOptions = inject(LoginOptionsService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly theme = inject(Theme);

  protected readonly me = this.auth.user;
  protected readonly looks = LOOK_OPTIONS;
  protected readonly look = this.theme.choice;
  protected readonly errorMessage = takeAuthError();
  protected readonly platforms = PLATFORM_OPTIONS;

  protected readonly form = new FormGroup({
    displayName: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(MAX_NAME)],
    }),
    platform: new FormControl<ContactPlatform>(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', {
      nonNullable: true,
      validators: [Validators.maxLength(MAX_HANDLE)],
    }),
  });
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');

  private readonly nameInput = viewChild<ElementRef<HTMLInputElement>>('nameInput');
  private readonly handleInput = viewChild<ElementRef<HTMLInputElement>>('handleInput');

  /** Login methods the backend has set up (for the 綁定 buttons). */
  protected readonly options = signal<LoginOptions | null>(null);
  protected readonly optionsFailed = signal(false);
  protected readonly linking = signal<LoginProviderName | null>(null);
  protected readonly linkError = signal<{ name: LoginProviderName; text: string } | null>(null);

  protected readonly roleLabel = computed(() => ROLE_LABELS[this.me()?.role ?? 0] ?? '使用者');
  protected readonly joined = computed(() => {
    const at = this.me()?.createdAt;
    return at ? formatDate(new Date(Number(at.seconds) * 1000)) : '';
  });

  protected readonly rows = computed<LoginMethodRow[]>(() => {
    const linked = this.me()?.linkedProviders ?? [];
    const enabled = this.options()?.providers ?? [];
    const rows: LoginMethodRow[] = [];
    for (const p of LOGIN_PROVIDERS) {
      const isLinked = linked.includes(p.provider);
      // A method that is not linked and not set up on the server cannot be linked: no row.
      if (!isLinked && !enabled.includes(p.name)) continue;
      rows.push({
        key: p.name,
        label: p.label,
        provider: p.provider,
        name: p.name,
        linked: isLinked,
        canUnlink: isLinked && linked.length > 1,
      });
    }
    if (linked.includes(LoginProvider.DEV)) {
      rows.push({
        key: 'dev',
        label: providerLabel(LoginProvider.DEV),
        provider: LoginProvider.DEV,
        name: null,
        linked: true,
        canUnlink: linked.length > 1,
      });
    }
    return rows;
  });

  /** The fold's second line: how many are linked, and the rule that goes with linking. */
  protected readonly methodsSummary = computed(() => {
    const linked = this.rows().filter((r) => r.linked).length;
    return `已綁定 ${linked} 種。綁定後每一種登入方式都能登入你這位使用者，至少要保留一種`;
  });
  /** Closed until the member opens it, or something in it went wrong. */
  protected readonly methodsOpen = signal(false);

  constructor() {
    const me = this.me();
    this.form.setValue({
      displayName: me?.displayName ?? '',
      platform: me?.defaultContact?.platform ?? ContactPlatform.UNSPECIFIED,
      handle: me?.defaultContact?.handle ?? '',
    });
    void this.loadOptions();
  }

  protected nameError(): string {
    const c = this.form.controls.displayName;
    if (!c.touched || c.valid) return '';
    return c.hasError('required') ? '請填寫顯示名稱' : `顯示名稱最多 ${MAX_NAME} 個字`;
  }

  protected handleError(): string {
    const c = this.form.controls.handle;
    if (!c.touched) return '';
    if (c.hasError('maxlength')) return `ID 最多 ${MAX_HANDLE} 個字`;
    return this.handleMissing() ? '請填寫 ID' : '';
  }

  /** A platform without an ID is not a contact. */
  private handleMissing(): boolean {
    const { platform, handle } = this.form.getRawValue();
    return platform !== ContactPlatform.UNSPECIFIED && handle.trim() === '';
  }

  /** 外觀: changes the page at once; nothing to save. */
  protected chooseLook(choice: ThemeChoice | undefined): void {
    if (choice) this.theme.choose(choice);
  }

  protected async save(): Promise<void> {
    this.form.markAllAsTouched();
    this.form.controls.displayName.setValue(this.form.controls.displayName.value.trim());
    if (this.form.controls.displayName.invalid) {
      this.nameInput()?.nativeElement.focus();
      return;
    }
    if (this.handleMissing() || this.form.controls.handle.invalid) {
      this.handleInput()?.nativeElement.focus();
      return;
    }
    const { displayName, platform, handle } = this.form.getRawValue();
    this.saveError.set('');
    this.saving.set(true);
    try {
      await this.account.updateMe(displayName, {
        platform,
        handle: handle.trim(),
        // The note is edited per order, not here: keep what is stored.
        note: this.me()?.defaultContact?.note ?? '',
      });
      this.toast.show('已儲存');
    } catch (err) {
      this.saveError.set(rpcErrorText(err));
    } finally {
      this.saving.set(false);
    }
  }

  protected async link(name: LoginProviderName): Promise<void> {
    this.linkError.set(null);
    this.linking.set(name);
    try {
      this.loginOptions.navigate(await this.loginOptions.startLink(name));
    } catch {
      this.linkError.set({ name, text: '無法開始綁定，請再試一次' });
      this.methodsOpen.set(true);
      this.linking.set(null);
    }
  }

  protected unlink(row: LoginMethodRow): void {
    this.dialogs.open(UiConfirmDialog, {
      data: {
        title: `解除 ${row.label} 綁定？`,
        body: `解除後就不能用 ${row.label} 登入；之後可以再綁定。`,
        action: '解除綁定',
        run: async () => {
          try {
            await this.account.unlinkIdentity(row.provider);
          } catch (err) {
            throw new Error(
              rpcErrorText(err, {
                [Code.FailedPrecondition]: '至少要保留一種登入方式',
              }),
              { cause: err },
            );
          }
        },
      },
    });
  }

  protected async loadOptions(): Promise<void> {
    this.optionsFailed.set(false);
    try {
      this.options.set(await this.loginOptions.load());
    } catch {
      this.optionsFailed.set(true);
      this.methodsOpen.set(true);
    }
  }

  protected logout(): void {
    void this.auth.logout();
  }
}
