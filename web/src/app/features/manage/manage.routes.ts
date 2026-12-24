import { inject } from '@angular/core';
import { Router, Routes, type CanActivateFn } from '@angular/router';
import { UserRole } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { askBeforeLeaving } from '../../shared/utils/unsaved-changes';
import { BOTTOM_NAV_DATA_KEY } from '../../core/layout/shell/shell';
import { SUB_PAGE_DATA_KEY } from './sub-page';

/** GB-01, EV-01: only organizers and sysadmins open new group buys and events; others go back to /manage. */
const canCreate: CanActivateFn = () => {
  const role = inject(AuthService).user()?.role;
  return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN
    ? true
    : inject(Router).createUrlTree(['/manage']);
};

const SETTINGS = () =>
  import('./group-buy/settings/group-buy-settings.component').then(
    (m) => m.GroupBuySettingsComponent,
  );

const EVENT_SETTINGS = () =>
  import('./event/settings/event-settings.component').then((m) => m.EventSettingsComponent);

export const MANAGER_ROUTES: Routes = [
  {
    path: '',
    title: '我經營的',
    loadComponent: () => import('./home/manage-home.component').then((m) => m.ManageHomeComponent),
  },
  // Sub-pages: a back link on phones instead of the bottom navigation.
  {
    path: 'g/new',
    title: '開新團購',
    loadComponent: SETTINGS,
    canActivate: [canCreate],
    canDeactivate: [askBeforeLeaving],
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
      {
        path: 'settings',
        title: '設定',
        loadComponent: SETTINGS,
        canDeactivate: [askBeforeLeaving],
      },
      {
        path: 'products',
        title: '商品',
        loadComponent: () =>
          import('./group-buy/products/products-page.component').then(
            (m) => m.ProductsPageComponent,
          ),
      },
      {
        path: 'products/proposals',
        data: { [SUB_PAGE_DATA_KEY]: true },
        title: '審核提出的商品',
        loadComponent: () =>
          import('./group-buy/proposals/proposal-review-page.component').then(
            (m) => m.ProposalReviewPageComponent,
          ),
      },
      {
        path: 'progress',
        title: '到貨進度',
        loadComponent: () =>
          import('./group-buy/progress/progress-page.component').then(
            (m) => m.ProgressPageComponent,
          ),
      },
      {
        path: 'progress/batch',
        data: { [SUB_PAGE_DATA_KEY]: true },
        title: '整批推進',
        loadComponent: () =>
          import('./group-buy/progress/progress-batch.component').then(
            (m) => m.ProgressBatchComponent,
          ),
      },
      {
        path: 'orders',
        title: '訂單',
        loadComponent: () =>
          import('./group-buy/orders/orders-page.component').then((m) => m.OrdersPageComponent),
      },
      // Before orders/:orderId, so 「new」 is not read as an order ID.
      {
        path: 'orders/new',
        data: { [SUB_PAGE_DATA_KEY]: true },
        title: '替別人建單',
        loadComponent: () =>
          import('./group-buy/orders/adjust-order-page.component').then(
            (m) => m.AdjustOrderPageComponent,
          ),
      },
      {
        path: 'orders/:orderId',
        data: { [SUB_PAGE_DATA_KEY]: true },
        title: '調整訂單',
        loadComponent: () =>
          import('./group-buy/orders/adjust-order-page.component').then(
            (m) => m.AdjustOrderPageComponent,
          ),
      },
      {
        path: 'orders/:orderId/deliver',
        data: { [SUB_PAGE_DATA_KEY]: true },
        title: '出貨',
        loadComponent: () =>
          import('./group-buy/orders/deliver-page.component').then((m) => m.DeliverPageComponent),
      },
      {
        path: 'payments',
        title: '付款',
        loadComponent: () =>
          import('./group-buy/payments/payments-page.component').then(
            (m) => m.PaymentsPageComponent,
          ),
      },
      {
        path: 'costs',
        title: '費用與獲利',
        loadComponent: () =>
          import('./group-buy/costs/costs-page.component').then((m) => m.CostsPageComponent),
      },
    ],
  },
  {
    path: 'e/new',
    title: '開新活動',
    loadComponent: EVENT_SETTINGS,
    canActivate: [canCreate],
    canDeactivate: [askBeforeLeaving],
    data: { [BOTTOM_NAV_DATA_KEY]: false },
  },
  // One event's management: the head and the tab bar around each tab.
  {
    path: 'e/:id',
    loadComponent: () => import('./event/event-frame.component').then((m) => m.EventFrameComponent),
    data: { [BOTTOM_NAV_DATA_KEY]: false },
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'registrations' },
      {
        path: 'registrations',
        title: '報名與出席',
        loadComponent: () =>
          import('./event/registrations/registrations-page.component').then(
            (m) => m.RegistrationsPageComponent,
          ),
      },
      {
        path: 'payments',
        title: '付款',
        loadComponent: () =>
          import('./event/payments/event-payments-page.component').then(
            (m) => m.EventPaymentsPageComponent,
          ),
      },
      {
        path: 'settings',
        title: '設定',
        loadComponent: EVENT_SETTINGS,
        canDeactivate: [askBeforeLeaving],
      },
    ],
  },
];
