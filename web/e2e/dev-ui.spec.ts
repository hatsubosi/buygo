import { expect, test } from '@playwright/test';
import { seriousViolations } from './a11y';

for (const theme of ['light', 'dark'] as const) {
  for (const [width, height] of [
    [390, 844],
    [1360, 900],
  ]) {
    test(`/dev/ui at ${width}px, ${theme}: screenshot, no sideways scroll and no serious accessibility problems`, async ({
      page,
    }) => {
      // No choice is stored, so the page follows the device.
      await page.emulateMedia({ colorScheme: theme });
      await page.setViewportSize({ width, height });
      await page.goto('/dev/ui');
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await expect(page.getByRole('heading', { name: '元件總覽' })).toBeVisible();
      // the skeleton only appears after 300 ms
      await expect(page.locator('ui-skeleton .row').first()).toBeAttached();
      await page.screenshot({
        path: `e2e/screenshots/dev-ui-${width}-${theme}.png`,
        fullPage: true,
      });
      const sideways = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(sideways).toBe(0);
      expect(await seriousViolations(page)).toEqual([]);
    });
  }
}
