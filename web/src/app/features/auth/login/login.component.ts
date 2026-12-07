import { Location } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';

/** Sentences for `?error=` codes (frontend.md「登入狀態」); 1-11 adds the rest of A-13's. */
const ERROR_MESSAGES: Record<string, string> = {
  suspended: '這位使用者已被停權，無法登入',
};

/**
 * Placeholder while login is rebuilt in stage 1 (1-11 builds the real page).
 * It already shows the suspension explanation: the error interceptor and the
 * login callback both send a suspended user here with `?error=suspended`.
 */
@Component({
  selector: 'app-login',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (errorMessage) {
      <p class="login-error" role="alert">{{ errorMessage }}</p>
    }
    <p class="notice">登入重做中</p>
  `,
  styles: [
    `
      :host {
        display: flex;
        flex-direction: column;
        gap: 24px;
        max-width: 420px;
        margin: 0 auto;
        padding: 48px 24px;
      }
      .login-error {
        margin: 0;
        padding: 12px 16px;
        border-radius: 12px;
        background: var(--danger-bg);
        color: var(--text);
        font-size: 15px;
      }
      .notice {
        margin: 0;
        text-align: center;
        font-size: 15px;
        color: var(--text-muted);
      }
    `,
  ],
})
export class LoginComponent {
  protected readonly errorMessage: string | null;

  constructor() {
    const route = inject(ActivatedRoute);
    const code = route.snapshot.queryParamMap.get('error');
    this.errorMessage = code ? (ERROR_MESSAGES[code] ?? null) : null;
    if (code !== null) {
      // Shown once: take the code out of the address (A-13).
      const router = inject(Router);
      const tree = router.createUrlTree([], {
        relativeTo: route,
        queryParams: { error: null },
        queryParamsHandling: 'merge',
      });
      inject(Location).replaceState(router.serializeUrl(tree));
    }
  }
}
