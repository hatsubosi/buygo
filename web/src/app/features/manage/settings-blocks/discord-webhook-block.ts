import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { Code, ConnectError } from '@connectrpc/connect';
import { UiAlert } from '../../../shared/ui/alert/alert';
import { UiButton } from '../../../shared/ui/button/button';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiToastService } from '../../../shared/ui/toast/toast.service';
import { rpcServerText } from '../../../shared/utils/rpc-error';

/**
 * Discord 頻道 of a settings page (NT-25), shared by group buys and events.
 * The address is a secret: it is pasted in and saved by its own RPC, never
 * shown again, so this is no part of the page's form. A stored address that
 * works can be sent one test message (NT-32). The page names it (a
 * row that folds) and leaves it out when the feature is off.
 */
@Component({
  selector: 'app-discord-webhook-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiAlert, UiButton, UiField, UiInput],
  template: `
    <p class="hint">開放、快截止、截止與商品到國內時，把名稱和頁面連結發到你的 Discord 頻道。</p>
    @if (failed()) {
      <ui-alert data-testid="webhook-state">發不出去，請重新貼上網址（不支援論壇頻道）</ui-alert>
    } @else {
      <p data-testid="webhook-state">{{ set() ? '已設定' : '還沒設定' }}</p>
    }
    @if (signedInOnly()) {
      <p class="hint">這一頁只有登入的人看得到，但頻道裡的人仍會看到名稱和連結。</p>
    }
    <ui-field label="Webhook 網址" hint="在 Discord 的頻道設定「整合」裡建立。存了之後不會再顯示。">
      <input
        uiInput
        type="url"
        autocomplete="off"
        spellcheck="false"
        [formControl]="url"
        (keydown.enter)="onEnter($event)"
      />
    </ui-field>
    @if (error()) {
      <ui-alert>{{ error() }}</ui-alert>
    }
    <div class="actions">
      <button uiButton="secondary" type="button" [disabled]="busy()" (click)="store()">
        儲存網址
      </button>
      @if (set() && !failed()) {
        <button uiButton="text" type="button" [disabled]="busy()" (click)="sendTest()">
          試發一則
        </button>
      }
      @if (set()) {
        <button uiButton="text-danger" type="button" [disabled]="busy()" (click)="clear()">
          清除
        </button>
      }
    </div>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }
    p {
      margin: 0;
    }
    .hint {
      color: var(--text-muted);
      font-size: 13px;
      line-height: 1.6;
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      gap: 8px 12px;
    }
  `,
})
export class DiscordWebhookBlockComponent {
  readonly set = input.required<boolean>();
  readonly failed = input.required<boolean>();
  /** 誰看得到 is 登入的人. */
  readonly signedInOnly = input.required<boolean>();
  /** Stores the address; '' clears it. */
  readonly save = input.required<(url: string) => Promise<unknown>>();
  /** Sends the test message and gives back the group buy or event after it. */
  readonly test = input.required<() => Promise<{ discordWebhookFailed: boolean }>>();
  /** Stored or tested: read the group buy or event again. */
  readonly changed = output<void>();

  private readonly toast = inject(UiToastService);
  protected readonly url = new FormControl('', { nonNullable: true });
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected onEnter(event: Event): void {
    event.preventDefault();
    void this.store();
  }

  protected async store(): Promise<void> {
    const url = this.url.value.trim();
    if (url) await this.send(url);
  }

  protected clear(): Promise<void> {
    return this.send('');
  }

  protected sendTest(): Promise<void> {
    return this.run(async () => {
      // No toast when what comes back is marked as failed: the alert above says so.
      if (!(await this.test()()).discordWebhookFailed) this.toast.show('已發到頻道');
    }, testErrorText);
  }

  private send(url: string): Promise<void> {
    return this.run(
      async () => {
        await this.save()(url);
        this.url.setValue('');
      },
      (err) => rpcServerText(err, [Code.InvalidArgument, Code.FailedPrecondition]),
    );
  }

  /** One call at a time; `text` is the sentence for a call that failed. */
  private async run(call: () => Promise<void>, text: (err: unknown) => string): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await call();
      this.changed.emit();
    } catch (err) {
      this.error.set(text(err));
    } finally {
      this.busy.set(false);
    }
  }
}

/**
 * The sentence for a test that failed. Unavailable is the code of the
 * server's 「Discord 現在沒有回應」 and also of a proxy's answer such as
 * "HTTP 502": its text is shown when it has Chinese in it.
 */
function testErrorText(err: unknown): string {
  const codes = [Code.InvalidArgument, Code.FailedPrecondition, Code.ResourceExhausted];
  if (err instanceof ConnectError && /\p{Script=Han}/u.test(err.rawMessage)) {
    codes.push(Code.Unavailable);
  }
  return rpcServerText(err, codes);
}
