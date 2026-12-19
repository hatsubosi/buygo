import {
  ApplicationConfig,
  inject,
  provideAppInitializer,
  provideZoneChangeDetection,
} from '@angular/core';
import {
  provideRouter,
  TitleStrategy,
  withComponentInputBinding,
  withRouterConfig,
} from '@angular/router';

import { routes } from './app.routes';
import { provideTransport } from './core/providers/transport.provider';
import { AuthService } from './core/auth/auth.service';
import { PageArrival } from './core/layout/page-arrival';
import { PageTitle } from './core/layout/page-title';
import { Theme } from './core/layout/theme';

export const appConfig: ApplicationConfig = {
  providers: [
    provideZoneChangeDetection({ eventCoalescing: true }),
    provideRouter(
      routes,
      withComponentInputBinding(),
      // Staying on a page after 「上一頁」 (unsaved changes) keeps the history as it was.
      withRouterConfig({ canceledNavigationResolution: 'computed' }),
    ),
    { provide: TitleStrategy, useExisting: PageTitle },
    provideAppInitializer(() => inject(Theme).start()),
    provideAppInitializer(() => inject(PageArrival).start()),
    provideTransport(),
    // Not awaited: the shell shows its frame while GetMe runs; guards wait for it.
    provideAppInitializer(() => void inject(AuthService).init()),
  ],
};
