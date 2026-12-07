import { inject } from '@angular/core';
import { CanActivateFn, Route, Router } from '@angular/router';
import { AuthService } from './auth.service';
import { UserRole } from '../api/gen/buygo/v1/user_pb';

/** Sysadmins only; others go home. Waits for the startup GetMe. */
export const adminGuard: CanActivateFn = async () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  await auth.whenReady();
  if (auth.user()?.role === UserRole.SYSADMIN) {
    return true;
  }
  return router.createUrlTree(['/']);
};

/** Anyone who manages something (GetMe.manages_anything); others go home. Waits for the startup GetMe. */
export const managesAnythingGuard: CanActivateFn = async () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  await auth.whenReady();
  if (auth.user()?.managesAnything) {
    return true;
  }
  return router.createUrlTree(['/']);
};

/**
 * Route option for pages guarded by role: when GetMe is read again after a
 * refusal (AU-07), AuthService re-navigates to the current URL and these
 * guards run again, sending the user home if they may no longer be there.
 */
export const RECHECK_ON_ROLE_CHANGE: Pick<Route, 'runGuardsAndResolvers'> = {
  runGuardsAndResolvers: 'always',
};
