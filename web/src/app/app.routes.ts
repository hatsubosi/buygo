import { Routes } from '@angular/router';
import { Shell } from './core/layout/shell/shell';
import { authGuard } from './core/auth/auth.guard';
import { adminGuard, managesAnythingGuard, RECHECK_ON_ROLE_CHANGE } from './core/auth/role.guard';
import { DEV_ROUTES } from './features/dev/dev.routes';

const ORDERING_REBUILT = '下單功能重做中，暫時不能下單';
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
      // The group buy pages are rebuilt from work item 2-10 (work item 2-3
      // replaced the API they used).
      {
        path: 'groupbuy',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: GROUP_BUY_REBUILT },
      },
      {
        path: 'groupbuy/:id',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: GROUP_BUY_REBUILT },
      },
      // Ordering is rebuilt in stage 3 (work item 2-0 removed the old pages).
      {
        path: 'groupbuy/:id/checkout',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: ORDERING_REBUILT },
      },
      {
        path: 'groupbuy/:id/order-confirmation/:orderId',
        loadComponent: () =>
          import('./features/rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
        data: { message: ORDERING_REBUILT },
      },
      {
        path: 'event',
        loadChildren: () => import('./features/event/event.routes').then((m) => m.EVENT_ROUTES),
      },
      {
        path: 'manager',
        loadChildren: () =>
          import('./features/manager/manager.routes').then((m) => m.MANAGER_ROUTES),
        canActivate: [authGuard, managesAnythingGuard],
        ...RECHECK_ON_ROLE_CHANGE,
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
        path: 'admin/categories',
        loadComponent: () =>
          import('./features/admin/category-management/category-management.component').then(
            (m) => m.CategoryManagementComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/price-templates',
        loadComponent: () =>
          import('./features/admin/price-template/price-template.component').then(
            (m) => m.PriceTemplateComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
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
