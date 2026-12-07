import { Routes } from '@angular/router';

/**
 * Development-only pages. Production builds swap this file for
 * dev.routes.production.ts (angular.json fileReplacements), so none of it ships.
 */
export const DEV_ROUTES: Routes = [
  {
    path: 'dev/ui',
    loadComponent: () => import('./ui-showcase/ui-showcase').then((m) => m.UiShowcase),
  },
];
