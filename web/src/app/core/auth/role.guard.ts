import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { AuthService } from './auth.service';
import { UserRole } from '../api/gen/buygo/v1/user_pb';

/** Organizers and sysadmins; others go home. Waits for the startup GetMe. */
export const managerGuard: CanActivateFn = async () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  await auth.whenReady();
  const role = auth.user()?.role;
  if (role === UserRole.ORGANIZER || role === UserRole.SYSADMIN) {
    return true;
  }
  return router.createUrlTree(['/']);
};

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
