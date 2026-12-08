import { inject } from '@angular/core';
import { Router, Routes, type CanActivateFn } from '@angular/router';
import { UserRole } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { BOTTOM_NAV_DATA_KEY } from '../../core/layout/shell/shell';

/** GB-01: only organizers and sysadmins open new group buys; others go back to /manage. */
const canCreateGroupBuy: CanActivateFn = () => {
  const role = inject(AuthService).user()?.role;
  return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN
    ? true
    : inject(Router).createUrlTree(['/manage']);
};

const SETTINGS = () =>
  import('./group-buy/settings/group-buy-settings.component').then(
    (m) => m.GroupBuySettingsComponent,
  );

export const MANAGER_ROUTES: Routes = [
  {
    path: '',
    loadComponent: () => import('./home/manage-home.component').then((m) => m.ManageHomeComponent),
  },
  // Sub-pages: a back link on phones instead of the bottom navigation.
  {
    path: 'g/new',
    loadComponent: SETTINGS,
    canActivate: [canCreateGroupBuy],
    data: { [BOTTOM_NAV_DATA_KEY]: false },
  },
  { path: 'g/:id/settings', loadComponent: SETTINGS, data: { [BOTTOM_NAV_DATA_KEY]: false } },
  // Products in 2-12 (work item 2-3 replaced the API the old page used).
  {
    path: 'g/:id/products',
    loadComponent: () =>
      import('../rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
    data: { message: '團購管理重做中，暫時不能使用' },
  },
  // The manager's orders and fulfillment are rebuilt in stage 4 (work item 2-0
  // removed the old pages).
  ...[
    'g/:id/progress',
    'g/:id/orders',
    'g/:id/orders/:orderId',
    'g/:id/payments',
    'g/:id/costs',
  ].map((path) => ({
    path,
    loadComponent: () =>
      import('../rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
    data: { message: '訂單管理與到貨重做中，暫時不能使用' },
  })),
  {
    path: 'event/create',
    loadComponent: () =>
      import('./event-form/event-form.component').then((m) => m.EventFormComponent),
  },
  {
    path: 'event/:id',
    loadComponent: () =>
      import('./event-detail/manager-event-detail.component').then(
        (m) => m.ManagerEventDetailComponent,
      ),
  },
  {
    path: 'event/:id/edit',
    loadComponent: () =>
      import('./event-form/event-form.component').then((m) => m.EventFormComponent),
  },
  {
    path: 'event/:id/items',
    loadComponent: () =>
      import('./event-items/manager-event-items.component').then(
        (m) => m.ManagerEventItemsComponent,
      ),
  },
];
