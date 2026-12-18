import type { AbstractControl, ValidationErrors } from '@angular/forms';

/** UR-01: the longest link a person may type, in characters (not UTF-16 units). */
export const MAX_LINK_CHARS = 2000;

/** The message under a link field that holds something other than an https link. */
export const HTTPS_LINK_MESSAGE = '請填 https:// 開頭的網址';

/**
 * Whether the server (service.checkURL, UR-01) takes this link: scheme `https`
 * in any case (Go's url.Parse lower-cases it), a non-empty host name, at most
 * 2,000 characters, no whitespace. The string is judged as it is; spaces
 * around a pasted link are the form's business (see `httpsLink`).
 */
export function isHttpsLink(link: string): boolean {
  if ([...link].length > MAX_LINK_CHARS || /\s/u.test(link)) return false;
  const m = /^https:\/\/([^/?#]*)/iu.exec(link);
  if (!m) return false;
  // Go's Hostname(): the authority without user info and port; `[::1]` loses its brackets.
  const host = m[1]
    .slice(m[1].lastIndexOf('@') + 1)
    .replace(/:\d*$/u, '')
    .replace(/^\[(.*)\]$/u, '$1');
  return host !== '';
}

/**
 * Validator for a field where a person types a link. Empty passes (a required
 * link adds `Validators.required`); spaces around the link are ignored because
 * the forms trim before they send. Errors: `url`, or `maxlength` (so the
 * field's usual "最多 N 字" line is used).
 */
export function httpsLink(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '').trim();
  if (v === '') return null;
  const length = [...v].length;
  if (length > MAX_LINK_CHARS) {
    return { maxlength: { requiredLength: MAX_LINK_CHARS, actualLength: length } };
  }
  return isHttpsLink(v) ? null : { url: true };
}
