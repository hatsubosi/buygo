import { EnvironmentProviders, Injector, inject, makeEnvironmentProviders } from '@angular/core';
import { createConnectTransport } from '@connectrpc/connect-web';
import { Transport } from '@connectrpc/connect';
import { TransportToken } from './transport.token';
import { errorInterceptor } from '../auth/error.interceptor';
import { writeGuardInterceptor } from '../auth/write-guard.interceptor';
import { environment } from '../../../environments/environment';

/** Every request carries the session cookie; nothing goes in a header. */
const fetchWithCookies: typeof fetch = (input, init) =>
  globalThis.fetch(input, { ...init, credentials: 'include' });

export function provideTransport(): EnvironmentProviders {
  return makeEnvironmentProviders([
    {
      provide: TransportToken,
      useFactory: (): Transport =>
        createConnectTransport({
          baseUrl: environment.apiUrl,
          useBinaryFormat: true,
          fetch: fetchWithCookies,
          // The error interceptor is outermost; the write guard runs inside it.
          interceptors: [
            errorInterceptor(inject(Injector)),
            writeGuardInterceptor(inject(Injector)),
          ],
        }),
    },
  ]);
}
