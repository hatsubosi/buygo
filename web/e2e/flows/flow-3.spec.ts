import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 3: organizer1 marks delivery per person.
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
  // The five cells of a row read as one picture: where that person's pieces are.
  await expect(user3.getByRole('img')).toHaveAccessibleName(/國內抵達 2/);
  await expect(user4.getByRole('img')).toHaveAccessibleName('國內抵達 1');
  // Nothing of user2's is in Taiwan: no 出貨, and the row says why.
  const user2 = table.locator('tbody tr', { hasText: 'user2' });
  await expect(user2.getByRole('link', { name: '出貨' })).toHaveCount(0);
  await expect(user2).toContainText('沒有已到國內的商品');
  expect(await seriousViolations(page)).toEqual([]);

  // user3: only the 抹茶巧克力 in Taiwan can be handed over.
  await user3.getByRole('link', { name: '出貨' }).click();
  await expect(page).toHaveURL(new RegExp(`/orders/[^/]+/deliver$`));
  await expect(page.getByRole('heading', { name: '交給user3' })).toBeVisible();
  await expect(
    page.locator('[data-item]', { hasText: '抹茶巧克力' }).getByRole('checkbox'),
  ).toBeChecked();
  // Not in Taiwan yet: listed, with no box to tick.
  const eyeMask = page.locator('[data-item]', { hasText: '蒸氣眼罩' });
  await expect(eyeMask).toBeVisible();
  await expect(eyeMask.getByRole('checkbox')).toHaveCount(0);
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 2 件為發送完成');
  expect(await seriousViolations(page)).toEqual([]);
  await page.getByTestId('deliver-submit').click();

  // The next person with goods in Taiwan is user4.
  const done = page.getByTestId('deliver-done');
  await expect(page.getByRole('heading', { name: '已出貨給user3' })).toBeVisible();
  await done.getByRole('link', { name: '下一位：user4（1 件）' }).click();
  await expect(page.getByRole('heading', { name: '交給user4' })).toBeVisible();
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 1 件為發送完成');
  await page.getByTestId('deliver-submit').click();

  // Nobody is left; the list shows what was delivered.
  await expect(done).toContainText('沒有其他有貨可出的人');
  await done.getByRole('link', { name: '回訂單列表' }).click();
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));
  await expect(user3.getByRole('img')).toHaveAccessibleName(/發送完成 2/);
  await expect(user4.getByRole('img')).toHaveAccessibleName('發送完成 1');
  for (const row of [user3, user4]) {
    await expect(row.getByRole('link', { name: '出貨' })).toHaveCount(0);
    await expect(row).toContainText('沒有已到國內的商品');
  }
  expect(await seriousViolations(page)).toEqual([]);
});
