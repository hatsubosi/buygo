import { expect, test } from '@playwright/test';
import { seriousViolations } from './a11y';

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`/dev/ui at ${width}px: screenshot and no serious accessibility problems`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height });
    await page.goto('/dev/ui');
    await expect(page.getByRole('heading', { name: '元件總覽' })).toBeVisible();
    // the skeleton only appears after 300 ms
    await expect(page.locator('ui-skeleton .card').first()).toBeAttached();
    await page.screenshot({ path: `e2e/screenshots/dev-ui-${width}.png`, fullPage: true });
    expect(await seriousViolations(page)).toEqual([]);
  });
}
