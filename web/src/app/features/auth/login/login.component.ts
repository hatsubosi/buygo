import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { takeAuthError } from '../../../core/auth/auth-error';
import { AuthService } from '../../../core/auth/auth.service';
import {
  type LoginOptions,
  LoginOptionsService,
  safeRedirect,
} from '../../../core/auth/login-options.service';
import { LOGIN_PROVIDERS, type LoginProviderName } from '../../../core/auth/login-providers';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { SiteLinks } from '../../../core/layout/site-links';
import { UiAlert } from '../../../shared/ui/alert/alert';
import { UiButton } from '../../../shared/ui/button/button';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiLogo } from '../../../shared/ui/logo/logo';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';

type DevRole = 'user' | 'organizer' | 'sysadmin';

const DEV_ROLES: readonly { value: DevRole; label: string }[] = [
  { value: 'user', label: '使用者' },
  { value: 'organizer', label: '主辦人' },
  { value: 'sysadmin', label: '系統管理員' },
];

/**
 * /login (frontend.md「路由」): one link per enabled login
 * method to /auth/{provider}/start, the `?error=` explanation block on top,
 * and, only when the backend has the fake login on, a development block.
 * A user who is already signed in is sent on to `redirect` (unless an
 * `error` has to be read first).
 */
@Component({
  selector: 'app-login',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    UiAlert,
    UiButton,
    UiField,
    UiInput,
    UiLogo,
    UiEmpty,
    UiLoadError,
    SiteLinks,
  ],
  templateUrl: './login.component.html',
  styleUrl: './login.component.css',
})
export class LoginComponent {
  private readonly auth = inject(AuthService);
  private readonly options = inject(LoginOptionsService);
  private readonly router = inject(Router);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly events = inject(EventService);

  protected readonly providers = LOGIN_PROVIDERS;
  protected readonly devRoles = DEV_ROLES;
  /** Where to go after login: the `redirect` query, or the home page. */
  protected readonly redirect = safeRedirect(
    inject(ActivatedRoute).snapshot.queryParamMap.get('redirect'),
  );
  protected readonly errorMessage = takeAuthError();

  /** Where the visitor was heading: undefined while its name loads, '' for nothing to show. */
  protected readonly destination = signal<string | undefined>('');

  protected readonly loaded = signal<LoginOptions | null>(null);
  protected readonly loading = signal(true);
  protected readonly failed = signal(false);

  protected readonly devName = new FormControl('', {
    nonNullable: true,
    validators: [Validators.required, Validators.maxLength(50)],
  });
  protected readonly devRole = new FormControl<DevRole>('user', { nonNullable: true });
  private readonly devNameValue = toSignal(this.devName.valueChanges, { initialValue: '' });
  private readonly devRoleValue = toSignal(this.devRole.valueChanges, { initialValue: 'user' });

  constructor() {
    void this.load();
    void this.nameDestination();
    void this.leaveIfSignedIn();
  }

  protected startUrl(name: string): string {
    return `/auth/${name}/start?redirect=${encodeURIComponent(this.redirect)}`;
  }

  /** The fake-login link; empty while the name is empty (the button is then disabled). */
  protected devUrl(): string {
    const name = this.devNameValue().trim();
    if (name === '') return '';
    const query = new URLSearchParams({ name, role: this.devRoleValue(), redirect: this.redirect });
    return `/auth/dev/login?${query.toString()}`;
  }

  protected enabled(name: LoginProviderName): boolean {
    return this.loaded()?.providers.includes(name) ?? false;
  }

  protected noMethods(): boolean {
    const o = this.loaded();
    return o !== null && o.providers.length === 0 && !o.devLogin;
  }

  protected async load(): Promise<void> {
    this.loading.set(true);
    this.failed.set(false);
    try {
      this.loaded.set(await this.options.load());
    } catch {
      this.failed.set(true);
    } finally {
      this.loading.set(false);
    }
  }

  /** A group buy's or event's name; nothing to sign in for is lost when it cannot be read. */
  private async nameDestination(): Promise<void> {
    const [, kind, id] = /^\/(g|e)\/([^/?#]+)/.exec(this.redirect) ?? [];
    if (!id) return;
    this.destination.set(undefined);
    try {
      const settings =
        kind === 'g'
          ? (await this.groupBuys.getGroupBuy(id)).groupBuy?.settings
          : (await this.events.getEvent(id)).event?.settings;
      this.destination.set(settings?.title ?? '');
    } catch {
      this.destination.set('');
    }
  }

  /** Someone already signed in has nothing to do here (an error on the way in is read first). */
  private async leaveIfSignedIn(): Promise<void> {
    await this.auth.whenReady();
    if (this.auth.isAuthenticated() && this.errorMessage === null) {
      await this.router.navigateByUrl(this.redirect, { replaceUrl: true });
    }
  }
}
