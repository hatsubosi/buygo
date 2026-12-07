import { Routes } from '@angular/router';
import { Shell } from './core/layout/shell/shell';
import { authGuard } from './core/auth/auth.guard';
import { adminGuard, managerGuard, managesAnythingGuard } from './core/auth/role.guard';
import { DEV_ROUTES } from './features/dev/dev.routes';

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
      {
        path: 'groupbuy',
        loadComponent: () =>
          import('./features/groupbuy/groupbuy-list/groupbuy-list.component').then(
            (m) => m.GroupBuyListComponent,
          ),
      },
      {
        path: 'groupbuy/:id',
        loadComponent: () =>
          import('./features/groupbuy/groupbuy-detail/groupbuy-detail.component').then(
            (m) => m.GroupBuyDetailComponent,
          ),
      },
      {
        path: 'groupbuy/:id/checkout',
        loadComponent: () =>
          import('./features/groupbuy/groupbuy-checkout/groupbuy-checkout.component').then(
            (m) => m.GroupBuyCheckoutComponent,
          ),
        canActivate: [authGuard],
      },
      {
        path: 'groupbuy/:id/order-confirmation/:orderId',
        loadComponent: () =>
          import('./features/groupbuy/order-confirmation/order-confirmation.component').then(
            (m) => m.OrderConfirmationComponent,
          ),
        canActivate: [authGuard],
      },
      {
        path: 'event',
        loadChildren: () => import('./features/event/event.routes').then((m) => m.EVENT_ROUTES),
      },
      {
        path: 'manager',
        loadChildren: () =>
          import('./features/manager/manager.routes').then((m) => m.MANAGER_ROUTES),
        canActivate: [authGuard, managerGuard],
      },
      {
        path: 'admin/categories',
        loadComponent: () =>
          import('./features/admin/category-management/category-management.component').then(
            (m) => m.CategoryManagementComponent,
          ),
        canActivate: [authGuard, adminGuard],
      },
      {
        path: 'admin/price-templates',
        loadComponent: () =>
          import('./features/admin/price-template/price-template.component').then(
            (m) => m.PriceTemplateComponent,
          ),
        canActivate: [authGuard, adminGuard],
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
        data: { bottomNav: false },
      },
      {
        path: 'user',
        loadChildren: () => import('./features/user/user.routes').then((m) => m.USER_ROUTES),
        canActivate: [authGuard],
      },
      // /dev/ui and other development pages; empty in production builds.
      ...DEV_ROUTES,
    ],
  },
  { path: '**', redirectTo: '' },
];
