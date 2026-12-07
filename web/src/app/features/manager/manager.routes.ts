import { Routes } from '@angular/router';

export const MANAGER_ROUTES: Routes = [
  {
    path: '',
    loadComponent: () =>
      import('./dashboard/manager-dashboard.component').then((m) => m.ManagerDashboardComponent),
  },
  {
    path: 'groupbuy/create',
    loadComponent: () =>
      import('./groupbuy-form/groupbuy-form.component').then((m) => m.GroupBuyFormComponent),
  },
  {
    path: 'groupbuy/:id/products',
    loadComponent: () =>
      import('./product-list/manager-product-list.component').then(
        (m) => m.ManagerProductListComponent,
      ),
  },
  {
    path: 'groupbuy/:id',
    loadComponent: () =>
      import('./groupbuy-detail/manager-groupbuy-detail.component').then(
        (m) => m.ManagerGroupBuyDetailComponent,
      ),
  },
  {
    path: 'groupbuy/:id/edit',
    loadComponent: () =>
      import('./groupbuy-form/groupbuy-form.component').then((m) => m.GroupBuyFormComponent),
  },
  // The manager's orders and fulfillment are rebuilt in stage 4 (work item 2-0
  // removed the old pages).
  ...['groupbuy/:id/orders', 'groupbuy/:id/orders/:orderId', 'groupbuy/:id/fulfillment'].map(
    (path) => ({
      path,
      loadComponent: () =>
        import('../rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
      data: { message: '訂單管理與到貨重做中，暫時不能使用' },
    }),
  ),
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
