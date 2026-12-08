import { Routes } from '@angular/router';

export const MANAGER_ROUTES: Routes = [
  {
    path: '',
    loadComponent: () => import('./home/manage-home.component').then((m) => m.ManageHomeComponent),
  },
  // Running a group buy: settings in 2-11, products in 2-12 (work item 2-3
  // replaced the API the old pages used).
  ...['g/new', 'g/:id/settings', 'g/:id/products'].map((path) => ({
    path,
    loadComponent: () =>
      import('../rebuilding/rebuilding.component').then((m) => m.RebuildingComponent),
    data: { message: '團購管理重做中，暫時不能使用' },
  })),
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
