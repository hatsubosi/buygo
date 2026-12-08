import { Routes } from '@angular/router';
import { BOTTOM_NAV_DATA_KEY, Shell } from './core/layout/shell/shell';
import { authGuard } from './core/auth/auth.guard';
import { adminGuard, managesAnythingGuard, RECHECK_ON_ROLE_CHANGE } from './core/auth/role.guard';
import { DEV_ROUTES } from './features/dev/dev.routes';

const MY_ORDERS_REBUILT = '我的訂單重做中，暫時不能查看';
const GROUP_BUY_REBUILT = '團購頁重做中，暫時不能瀏覽';

export const routes: Routes = [
  {
    path: 'login',
    loadComponent: () =>
      import('./features/auth/login/login.component').then((m) => m.LoginComponent),
  },
  {
    path: '',
    component: Shell,
    children: [
      {
        path: '',
        loadComponent: () => import('./features/home/home.component').then((m) => m.HomeComponent),
      },
      // The group buy page and product detail (3-9) share one selection.
      {
        path: 'g/:id',
        loadComponent: () =>
          import('./features/groupbuy/shop-page.component').then((m) => m.ShopPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/p/:productId',
        loadComponent: () =>
          import('./features/groupbuy/product-page.component').then((m) => m.ProductPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // The ordering steps (3-10): one draft over three pages, sent on the last.
      {
        path: 'g/:id/notice',
        loadComponent: () =>
          import('./features/groupbuy/notice-page.component').then((m) => m.NoticePageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/checkout',
        loadComponent: () =>
          import('./features/groupbuy/checkout-page.component').then(
            (m) => m.CheckoutPageComponent,
          ),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/confirm',
        loadComponent: () =>
          import('./features/groupbuy/confirm-page.component').then((m) => m.ConfirmPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/order',
        loadComponent: () =>
          import('./features/groupbuy/my-order-page.component').then((m) => m.MyOrderPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/order/pay',
        loadComponent: () =>
          import('./features/groupbuy/pay-page.component').then((m) => m.PayPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // Old addresses of the group buy page.
      { path: 'groupbuy/:id', redirectTo: 'g/:id' },
      { path: 'groupbuy/:id/**', redirectTo: 'g/:id' },
      {
        path: 'groupbuy',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: GROUP_BUY_REBUILT },
      },
      {
        path: 'event',
        loadChildren: () => import('./features/event/event.routes').then((m) => m.EVENT_ROUTES),
      },
      {
        path: 'manage',
        loadChildren: () => import('./features/manage/manage.routes').then((m) => m.MANAGER_ROUTES),
        canActivate: [authGuard, managesAnythingGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      // The manager area used to live under the old manager path.
      { path: 'manager', pathMatch: 'full', redirectTo: 'manage' },
      {
        path: 'manager/**',
        redirectTo: ({ url }) =>
          '/manage/' +
          url
            .slice(1)
            .map((s) => s.path)
            .join('/'),
      },
      {
        path: 'invite/:token',
        loadComponent: () =>
          import('./features/invite/accept-invite.component').then((m) => m.AcceptInviteComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      { path: 'admin', pathMatch: 'full', redirectTo: 'admin/users' },
      {
        path: 'admin/users',
        loadComponent: () =>
          import('./features/admin/users/admin-users.component').then((m) => m.AdminUsersComponent),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'orders',
        loadComponent: () =>
          import('./features/orders/orders.component').then((m) => m.OrdersComponent),
        canActivate: [authGuard],
      },
      {
        path: 'me',
        loadComponent: () =>
          import('./features/profile/profile.component').then((m) => m.ProfileComponent),
        canActivate: [authGuard],
      },
      {
        path: 'me/tokens',
        loadComponent: () =>
          import('./features/profile/tokens/tokens.component').then((m) => m.TokensComponent),
        canActivate: [authGuard, managesAnythingGuard],
        ...RECHECK_ON_ROLE_CHANGE,
        data: { bottomNav: false },
      },
      {
        path: 'user',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: MY_ORDERS_REBUILT },
      },
      {
        path: 'user/**',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: MY_ORDERS_REBUILT },
      },
      // /dev/ui and other development pages; empty in production builds.
      ...DEV_ROUTES,
    ],
  },
  { path: '**', redirectTo: '' },
];
