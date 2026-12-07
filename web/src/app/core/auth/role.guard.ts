import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { AuthService } from './auth.service';
import { UserRole } from '../api/gen/buygo/v1/user_pb';

export const managerGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  const user = auth.user();

  if (user && (user.role === UserRole.ORGANIZER || user.role === UserRole.SYSADMIN)) {
    return true;
  }

  // Redirect to home if not authorized
  return router.createUrlTree(['/']);
};

export const adminGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  const user = auth.user();

  if (user && user.role === UserRole.SYSADMIN) {
    return true;
  }

  // Redirect to home if not authorized
  return router.createUrlTree(['/']);
};
