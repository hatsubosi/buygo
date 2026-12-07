import { Injector } from '@angular/core';
import { Code, ConnectError, Interceptor } from '@connectrpc/connect';
import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { AuthService } from './auth.service';

const errorMessages: Partial<Record<Code, string>> = {
  [Code.NotFound]: 'Resource not found',
  [Code.PermissionDenied]: 'Access denied',
  [Code.Internal]: 'Server error, please try again',
  [Code.Unavailable]: 'Service unavailable, please try again later',
};

/** True for the interceptor's refusal of a suspended user (A-13). */
export function isSuspended(err: ConnectError): boolean {
  return (
    err.code === Code.PermissionDenied &&
    err.findDetails(ErrorDetailSchema).some((d) => d.reason === 'SUSPENDED')
  );
}

/**
 * Handles Connect errors for every RPC: Unauthenticated goes to the login
 * page, SUSPENDED to its explanation, other refusals re-read GetMe (the role
 * may have changed, AU-07); other errors get a toast. AuthService is looked
 * up per error because it itself needs the transport this interceptor is in.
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
        } else {
          if (err.code === Code.PermissionDenied) {
            void auth.refresh();
          }
          injector.get(UiToastService).error(errorMessages[err.code] ?? err.message);
        }
      }
      throw err;
    }
  };
};
