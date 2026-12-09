import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 3 (work item 4-14): organizer1 marks delivery per person.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET). In the
// seed user3 has 抹茶巧克力 2 in Taiwan (and more goods on the way) and user4
// has 保養面膜 1 in Taiwan; user2 has nothing there.

test('flow 3: delivering to one person at a time', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  await page.setViewportSize({ width: 1360, height: 900 });
  await devLogin(page, 'organizer1', 'organizer');
  const id = await openGroupBuyId(page.request, origin);

  await page.goto(`/manage/g/${id}/orders`);
  const table = page.getByTestId('orders-table');
  await expect(table).toBeVisible();
  await expect(table.locator('tbody tr')).toHaveCount(3);
  const user3 = table.locator('tbody tr', { hasText: 'user3' });
  const user4 = table.locator('tbody tr', { hasText: 'user4' });
  await expect(user3).toContainText('國內抵達 2');
  await expect(user4).toContainText('國內抵達 1');
  await expect(table.locator('tbody tr', { hasText: 'user2' }).getByText('出貨')).toBeDisabled();
  expect(await seriousViolations(page)).toEqual([]);

  // user3: only the 抹茶巧克力 in Taiwan can be handed over.
  await user3.getByRole('link', { name: '出貨' }).click();
  await expect(page).toHaveURL(new RegExp(`/orders/[^/]+/deliver$`));
  await expect(page.getByTestId('deliver-title')).toHaveText('交給user3');
  await expect(
    page.locator('[data-item]', { hasText: '抹茶巧克力' }).getByRole('checkbox'),
  ).toBeChecked();
  await expect(
    page.locator('[data-item]', { hasText: '蒸氣眼罩' }).getByRole('checkbox'),
  ).toBeDisabled();
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 2 件為發送完成');
  expect(await seriousViolations(page)).toEqual([]);
  await page.getByTestId('deliver-submit').click();

  // The next person with goods in Taiwan is user4.
  await expect(page.getByTestId('deliver-title')).toHaveText('交給user4');
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 1 件為發送完成');
  await page.getByTestId('deliver-submit').click();

  // Nobody is left, so we are back on the list, which shows what was delivered.
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));
  await expect(user3).toContainText('發送完成 2');
  await expect(user4).toContainText('發送完成 1');
  await expect(user3.getByText('出貨')).toBeDisabled();
  await expect(user4.getByText('出貨')).toBeDisabled();
  expect(await seriousViolations(page)).toEqual([]);
});
