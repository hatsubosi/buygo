import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
  Injector,
  signal,
} from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { Code } from '@connectrpc/connect';
import { AuthService } from '../../../core/auth/auth.service';
import { AccountService } from '../../../core/user/account.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiSheet } from '../../../shared/ui/sheet/sheet';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { rpcErrorText, rpcServerText } from '../../../shared/utils/rpc-error';

const SENT = '確認信寄送中，可能要幾分鐘才會收到';
/** The refusals whose sentences the server writes for the person at the screen. */
const TOLD = [Code.InvalidArgument, Code.FailedPrecondition, Code.ResourceExhausted];

/**
 * 通知, on /me: the address mail goes to and its state, a change of address
 * (in effect once the link in the letter is used) and the two switches. The
 * switches save at once. A site that sends no mail says so and offers neither.
 */
@Component({
  selector: 'app-notification-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiChoice, UiField, UiInput, UiSheet],
  templateUrl: './notification-settings.component.html',
  styleUrl: './notification-settings.component.css',
})
export class NotificationSettingsComponent {
  private readonly account = inject(AccountService);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  protected readonly me = inject(AuthService).user;

  protected readonly form = new FormGroup({
    email: new FormControl('', { nonNullable: true }),
  });
  protected readonly sending = signal<'again' | 'new' | null>(null);
  protected readonly saving = signal(false);
  /** With an address on file, the field for another one is open. */
  protected readonly changing = signal(false);
  protected readonly emailError = signal('');
  protected readonly error = signal('');

  /** Opens or folds the field for another address; opening moves focus to it. */
  protected toggleChange(): void {
    this.changing.update((open) => !open);
    if (!this.changing()) return;
    afterNextRender(
      () => this.host.nativeElement.querySelector<HTMLInputElement>('input[type="email"]')?.focus(),
      { injector: this.injector },
    );
  }

  protected async resend(): Promise<void> {
    await this.request('again', '');
  }

  protected async change(): Promise<void> {
    const email = this.form.controls.email.value.trim();
    if (!email) {
      this.emailError.set('請填寫信箱');
      return;
    }
    await this.request('new', email);
  }

  private async request(which: 'again' | 'new', email: string): Promise<void> {
    if (this.sending()) return;
    this.sending.set(which);
    this.emailError.set('');
    this.error.set('');
    try {
      await this.account.requestEmailConfirmation(email);
      this.form.reset();
      this.toast.show(SENT);
    } catch (err) {
      (which === 'new' ? this.emailError : this.error).set(rpcServerText(err, TOLD));
    } finally {
      this.sending.set(null);
    }
  }

  protected async toggle(which: 'activity' | 'deadline', event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    this.saving.set(true);
    this.error.set('');
    try {
      // Only the one toggled: the other may have been switched off by the
      // link in a letter since this page was opened.
      await this.account.updateNotificationSettings(
        which === 'activity' ? { notifyActivity: box.checked } : { notifyDeadline: box.checked },
      );
      this.toast.show('已儲存');
    } catch (err) {
      // What is shown stays what is stored.
      box.checked = !box.checked;
      this.error.set(rpcErrorText(err));
    } finally {
      this.saving.set(false);
    }
  }
}
