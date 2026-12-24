import { Routes } from '@angular/router';
import { BOTTOM_NAV_DATA_KEY, Shell } from './core/layout/shell/shell';
import { authGuard } from './core/auth/auth.guard';
import { adminGuard, managesAnythingGuard, RECHECK_ON_ROLE_CHANGE } from './core/auth/role.guard';
import { DEV_ROUTES } from './features/dev/dev.routes';

export const routes: Routes = [
  {
    path: 'login',
    title: '登入',
    loadComponent: () =>
      import('./features/auth/login/login.component').then((m) => m.LoginComponent),
  },
  {
    path: '',
    component: Shell,
    children: [
      {
        path: '',
        title: '首頁',
        loadComponent: () => import('./features/home/home.component').then((m) => m.HomeComponent),
      },
      // The group buy page and product detail share one selection.
      {
        path: 'g/:id',
        title: '團購',
        loadComponent: () =>
          import('./features/groupbuy/shop-page.component').then((m) => m.ShopPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/p/:productId',
        title: '商品',
        loadComponent: () =>
          import('./features/groupbuy/product-page.component').then((m) => m.ProductPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // The ordering steps: one draft over three pages, sent on the last.
      {
        path: 'g/:id/notice',
        title: '注意事項',
        loadComponent: () =>
          import('./features/groupbuy/notice-page.component').then((m) => m.NoticePageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/checkout',
        title: '取貨與聯絡',
        loadComponent: () =>
          import('./features/groupbuy/checkout-page.component').then(
            (m) => m.CheckoutPageComponent,
          ),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/confirm',
        title: '確認送出',
        loadComponent: () =>
          import('./features/groupbuy/confirm-page.component').then((m) => m.ConfirmPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/order',
        title: '我的訂單',
        loadComponent: () =>
          import('./features/groupbuy/my-order-page.component').then((m) => m.MyOrderPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/order/pay',
        title: '回報付款',
        loadComponent: () =>
          import('./features/groupbuy/pay-page.component').then((m) => m.PayPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // What the member proposed to be bought (proxy mode).
      {
        path: 'g/:id/proposals',
        title: '我提出的商品',
        loadComponent: () =>
          import('./features/groupbuy/proposals-page.component').then(
            (m) => m.ProposalsPageComponent,
          ),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/proposals/new',
        title: '提出商品',
        loadComponent: () =>
          import('./features/groupbuy/proposal-form-page.component').then(
            (m) => m.ProposalFormPageComponent,
          ),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'g/:id/proposals/:proposalId/edit',
        title: '修改提出的商品',
        loadComponent: () =>
          import('./features/groupbuy/proposal-form-page.component').then(
            (m) => m.ProposalFormPageComponent,
          ),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // The event page and registration, and reporting a payment on it.
      {
        path: 'e/:id',
        title: '活動',
        loadComponent: () =>
          import('./features/event/event-page.component').then((m) => m.EventPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'e/:id/pay',
        title: '回報付款',
        loadComponent: () =>
          import('./features/event/event-pay-page.component').then((m) => m.EventPayPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // Old addresses of the group buy page.
      { path: 'groupbuy/:id', redirectTo: 'g/:id' },
      { path: 'groupbuy/:id/**', redirectTo: 'g/:id' },
      // The old group-buy list is the home page now.
      { path: 'groupbuy', pathMatch: 'full', redirectTo: '' },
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
        title: '管理員邀請',
        loadComponent: () =>
          import('./features/invite/accept-invite.component').then((m) => m.AcceptInviteComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        // The link of a confirmation letter; only the person who asked may use it.
        path: 'email/confirm/:token',
        title: '確認信箱',
        loadComponent: () =>
          import('./features/email/confirm-email.component').then((m) => m.ConfirmEmailComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        // The link at the foot of a letter: no login.
        path: 'notifications/off/:token/:class',
        title: '關閉通知信',
        loadComponent: () =>
          import('./features/email/turn-off.component').then(
            (m) => m.TurnOffNotificationsComponent,
          ),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        // Opened by scanning a registrant's 報到 QR; the API decides who may see it.
        path: 'checkin/:code',
        title: '報到',
        loadComponent: () =>
          import('./features/checkin/checkin-page.component').then((m) => m.CheckinPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        // Opened by scanning a member's 取貨 QR; the API decides who may see it.
        path: 'pickup/:code',
        title: '取貨',
        loadComponent: () =>
          import('./features/pickup/pickup-page.component').then((m) => m.PickupPageComponent),
        canActivate: [authGuard],
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      { path: 'admin', pathMatch: 'full', redirectTo: 'admin/users' },
      {
        path: 'admin/users',
        title: '使用者',
        loadComponent: () =>
          import('./features/admin/users/admin-users.component').then((m) => m.AdminUsersComponent),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/group-buys',
        title: '所有團購',
        loadComponent: () =>
          import('./features/admin/all-items/all-group-buys.component').then(
            (m) => m.AllGroupBuysComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/events',
        title: '所有活動',
        loadComponent: () =>
          import('./features/admin/all-items/all-events.component').then(
            (m) => m.AllEventsComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/templates',
        title: '模板',
        loadComponent: () =>
          import('./features/admin/templates/admin-templates.component').then(
            (m) => m.AdminTemplatesComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/announcements',
        title: '公告',
        loadComponent: () =>
          import('./features/admin/announcements/admin-announcements.component').then(
            (m) => m.AdminAnnouncementsComponent,
          ),
        canActivate: [authGuard, adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'orders',
        title: '我的訂單',
        loadComponent: () =>
          import('./features/orders/orders.component').then((m) => m.OrdersComponent),
        canActivate: [authGuard],
      },
      {
        path: 'me',
        title: '個人',
        loadComponent: () =>
          import('./features/profile/profile.component').then((m) => m.ProfileComponent),
        canActivate: [authGuard],
      },
      {
        path: 'me/tokens',
        title: '存取權杖',
        loadComponent: () =>
          import('./features/profile/tokens/tokens.component').then((m) => m.TokensComponent),
        canActivate: [authGuard, managesAnythingGuard],
        ...RECHECK_ON_ROLE_CHANGE,
        data: { bottomNav: false },
      },
      {
        path: 'me/delete',
        title: '刪除我的資料',
        loadComponent: () =>
          import('./features/profile/delete/delete-me.component').then((m) => m.DeleteMeComponent),
        canActivate: [authGuard],
        data: { bottomNav: false },
      },
      {
        path: 'privacy',
        title: '隱私權政策',
        loadComponent: () =>
          import('./features/legal/privacy-page.component').then((m) => m.PrivacyPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      {
        path: 'terms',
        title: '服務條款',
        loadComponent: () =>
          import('./features/legal/terms-page.component').then((m) => m.TermsPageComponent),
        data: { [BOTTOM_NAV_DATA_KEY]: false },
      },
      // The old 我的訂單 pages (/user/dashboard and the rest) are /orders now.
      { path: 'user', pathMatch: 'full', redirectTo: 'orders' },
      { path: 'user/**', redirectTo: 'orders' },
      // /dev/ui and other development pages; empty in production builds.
      ...DEV_ROUTES,
    ],
  },
  { path: '**', redirectTo: '' },
];
