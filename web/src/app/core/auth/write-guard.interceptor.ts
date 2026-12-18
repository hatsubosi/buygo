import { Injector } from '@angular/core';
import type { Interceptor } from '@connectrpc/connect';
import { AuthService } from './auth.service';

/** RPCs that only read; every other one changes something (proto naming). */
const READ_PREFIXES = ['Get', 'List', 'Preview'];

/** Whether the RPC named `method` (e.g. "SaveMyOrder") changes something. */
export function isWrite(method: string): boolean {
  return !READ_PREFIXES.some((p) => method.startsWith(p));
}

/**
 * No write goes out as a user other than the one the tab shows (frontend.md
 * 「登入狀態」): every write first asks AuthService, which holds it while the
 * check after a return to the tab runs and refuses it once someone else is
 * signed in. Reads go straight through; GetMe is itself the check.
 * AuthService is looked up per request because it needs this transport.
 */
export const writeGuardInterceptor = (injector: Injector): Interceptor => {
  return (next) => async (req) => {
    if (isWrite(req.method.name)) await injector.get(AuthService).beforeWrite();
    return next(req);
  };
};
