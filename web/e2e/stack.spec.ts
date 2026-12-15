import { expect, test } from '@playwright/test';
import { seriousViolations } from './a11y';

test('home page: title, shell and no serious accessibility problems', async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  await page.goto('/');
  await expect(page).toHaveTitle('首頁・BuyGo');
  const nav = page.locator('nav[aria-label="主選單"]');
  await expect(nav).toBeVisible();
  await expect(nav.getByRole('link', { name: /buygo/i }).first()).toBeVisible();
  expect(await seriousViolations(page)).toEqual([]);
});
