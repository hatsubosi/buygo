import { afterNextRender, DestroyRef, inject } from '@angular/core';

interface Connection {
  saveData?: boolean;
}

/** How long a browser without idle callbacks (Safari) waits before fetching. */
export const IDLE_FALLBACK_MS = 2000;

/**
 * Fetches the code of the page the visitor most likely opens next, once this
 * page is drawn and the browser has nothing to do (frontend.md「用到才載入」),
 * so pressing the button does not wait for a download. Code only: `load` is
 * the same `import()` the route uses, and no data is read.
 * Nothing is fetched when the device asks to save data, nor after the page
 * is left. Call it in a constructor:
 * `preloadWhenIdle(() => import('./checkout-page.component'))`
 */
export function preloadWhenIdle(load: () => Promise<unknown>): void {
  const destroyRef = inject(DestroyRef);
  afterNextRender(() => {
    const connection = (navigator as Navigator & { connection?: Connection }).connection;
    if (connection?.saveData) return;
    // A failed fetch costs nothing: the route fetches again when it is opened.
    const run = () => void load().catch(() => undefined);
    if (typeof requestIdleCallback === 'function') {
      const id = requestIdleCallback(run);
      destroyRef.onDestroy(() => cancelIdleCallback(id));
    } else {
      const timer = setTimeout(run, IDLE_FALLBACK_MS);
      destroyRef.onDestroy(() => clearTimeout(timer));
    }
  });
}
