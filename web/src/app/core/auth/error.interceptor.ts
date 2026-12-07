import { Injector } from '@angular/core';
import { Code, ConnectError, Interceptor } from '@connectrpc/connect';
import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { AuthService } from './auth.service';

/** True for the interceptor's refusal of a suspended user (A-13). */
export function isSuspended(err: ConnectError): boolean {
  return (
    err.code === Code.PermissionDenied &&
    err.findDetails(ErrorDetailSchema).some((d) => d.reason === 'SUSPENDED')
  );
}

/**
 * Handles the login side of Connect errors for every RPC: Unauthenticated
 * goes to the login page, SUSPENDED to its explanation, and other refusals
 * re-read GetMe (the role may have changed, AU-07). Every other error is
 * left to the page that made the call, which shows it beside the operation
 * (frontend.md「錯誤」); no toast here. AuthService is looked up per error
 * because it itself needs the transport this interceptor is in.
 */
export const errorInterceptor = (injector: Injector): Interceptor => {
  return (next) => async (req) => {
    try {
      return await next(req);
    } catch (err) {
      if (err instanceof ConnectError) {
        const auth = injector.get(AuthService);
        if (err.code === Code.Unauthenticated) {
          auth.handleUnauthenticated();
        } else if (isSuspended(err)) {
          auth.handleSuspended();
        } else if (err.code === Code.PermissionDenied) {
          void auth.refresh();
        }
      }
      throw err;
    }
  };
};
