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
  // One group buy's management: the head and the tab bar around each tab
  // (frontend.md「導覽」); no bottom navigation on any of them.
  {
    path: 'g/:id',
    loadComponent: () =>
      import('./group-buy/group-buy-frame.component').then((m) => m.GroupBuyFrameComponent),
    data: { [BOTTOM_NAV_DATA_KEY]: false },
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'progress' },
      { path: 'settings', loadComponent: SETTINGS },
      {
        path: 'products',
        loadComponent: () =>
          import('./group-buy/products/products-page.component').then(
            (m) => m.ProductsPageComponent,
          ),
      },
      {
        path: 'progress',
        loadComponent: () =>
          import('./group-buy/progress/progress-page.component').then(
            (m) => m.ProgressPageComponent,
          ),
      },
      {
        path: 'progress/batch',
        loadComponent: () =>
          import('./group-buy/progress/progress-batch.component').then(
            (m) => m.ProgressBatchComponent,
          ),
      },
      {
        path: 'orders',
        loadComponent: () =>
          import('./group-buy/orders/orders-page.component').then((m) => m.OrdersPageComponent),
      },
      // Before orders/:orderId, so 「new」 is not read as an order ID.
      {
        path: 'orders/new',
        loadComponent: () =>
          import('./group-buy/orders/adjust-order-page.component').then(
            (m) => m.AdjustOrderPageComponent,
          ),
      },
      {
        path: 'orders/:orderId',
        loadComponent: () =>
          import('./group-buy/orders/adjust-order-page.component').then(
            (m) => m.AdjustOrderPageComponent,
          ),
      },
      {
        path: 'orders/:orderId/deliver',
        loadComponent: () =>
          import('./group-buy/orders/deliver-page.component').then((m) => m.DeliverPageComponent),
      },
      {
        path: 'payments',
        loadComponent: () =>
          import('./group-buy/payments/payments-page.component').then(
            (m) => m.PaymentsPageComponent,
          ),
      },
      // The rest of stage 4 fills this in.
      ...['costs'].map((path) => ({
        path,
        loadComponent: () =>
          import('../rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: '訂單管理與到貨重做中，暫時不能使用' },
      })),
    ],
  },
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
