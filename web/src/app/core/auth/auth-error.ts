import { Location } from '@angular/common';
import { inject } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';

/** Fallback for a code we do not know (also for an empty one). */
export const UNKNOWN_AUTH_ERROR = '登入失敗，請再試一次';

/**
 * The seven `?error=` codes of A-13 (algorithms.md「錯誤代碼」), one sentence
 * each. 「登入方式」 is the user-facing word for a provider (GLOSSARY.md).
 */
const AUTH_ERROR_MESSAGES: Record<string, string> = {
  state_invalid: '登入已逾時或中斷，請再試一次',
  provider_denied: '你在登入方式那邊取消了授權，沒有完成',
  provider_error: '登入方式那邊暫時出問題，請稍後再試',
  link_session_mismatch: '綁定時登入的人已經改變，請重新登入後再綁定',
  identity_taken: '這個登入方式的帳號已經屬於另一位使用者，無法綁定',
  provider_already_linked: '你已經綁定過這種登入方式的另一個帳號，要換的話請先解除原本的',
  suspended: '這位使用者已被停權，無法登入',
};

/** The sentence for an `error` code; unknown codes get the generic one. */
export function authErrorMessage(code: string): string {
  return Object.hasOwn(AUTH_ERROR_MESSAGES, code) ? AUTH_ERROR_MESSAGES[code] : UNKNOWN_AUTH_ERROR;
}

/**
 * For /login and /me: reads `?error=<code>` once, removes it from the address
 * (history.replaceState via Location, as A-13 says: shown once) and returns
 * the sentence to show, or null when there was no `error`. Call it from an
 * injection context (a component constructor).
 */
export function takeAuthError(): string | null {
  const route = inject(ActivatedRoute);
  const router = inject(Router);
  const location = inject(Location);
  const code = route.snapshot.queryParamMap.get('error');
  if (code === null) return null;
  const tree = router.createUrlTree([], {
    relativeTo: route,
    queryParams: { error: null },
    queryParamsHandling: 'merge',
  });
  location.replaceState(router.serializeUrl(tree));
  return authErrorMessage(code);
}
