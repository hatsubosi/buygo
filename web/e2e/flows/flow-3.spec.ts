import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, myPickupCode, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 3: organizer1 marks delivery per person.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET). In the
// seed user3 has 抹茶巧克力 2 in Taiwan (and more goods on the way) and user4
// has 保養面膜 1 in Taiwan; user2 has nothing there. Also records tracking
// numbers beside the seeded ones (two domestic on user3's order, one overseas
// on the group buy): a domestic one on user3's deliver page (the member sees
// it under 貨到哪了) and an overseas one on 到貨進度 (the member's answer lacks it).

const DOMESTIC = 'TW-E2E-DOM-3';
const OVERSEAS = 'JP-E2E-OVS-1';

test('flow 3: delivering to one person at a time', async ({ page, baseURL, browser }) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  await page.setViewportSize({ width: 1360, height: 900 });
  await devLogin(page, 'organizer1', 'organizer');
  const id = await openGroupBuyId(page.request, origin);

  // user3's 取貨 QR, scanned: someone who does not run the group buy (its owner
  // included) is told nothing was found; the organizer lands on the deliver page.
  const ownerContext = await browser.newContext({ baseURL });
  const owner = await ownerContext.newPage();
  await devLogin(owner, 'user3', 'user');
  const code = await myPickupCode(owner.request, origin, id);
  await owner.goto(`/pickup/${code}`);
  await expect(owner.getByText('找不到這筆訂單，或你不是這個團購的主辦人或管理員')).toBeVisible();
  expect(await seriousViolations(owner)).toEqual([]);
  await ownerContext.close();
  await page.goto(`/pickup/${code}`);
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders/[^/]+/deliver$`));
  await expect(page.getByRole('heading', { name: '交給user3' })).toBeVisible();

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

  // A domestic number belongs to this order; it saves on its own, before 出貨.
  const tracking = page.getByTestId('tracking-numbers');
  await expect(tracking.locator('[data-tracking]')).toHaveCount(2);
  await tracking.getByRole('button', { name: '新增追蹤號碼' }).click();
  await expect(tracking.getByTestId('tracking-number')).toBeFocused();
  await tracking.getByTestId('tracking-number').fill(DOMESTIC);
  await tracking.getByTestId('tracking-note').fill('黑貓第 1 箱');
  await tracking.getByTestId('tracking-form').getByRole('button', { name: '新增' }).click();
  await expect(tracking.locator('[data-tracking]')).toHaveCount(3);
  const recorded = tracking.locator('[data-tracking]', { hasText: DOMESTIC });
  await expect(recorded).toHaveCount(1);
  await expect(recorded).toContainText('黑貓第 1 箱');
  await expect(tracking.getByRole('button', { name: `編輯追蹤號碼 ${DOMESTIC}` })).toBeVisible();
  // The form closed: focus is on the button that adds the next one.
  await expect(tracking.getByRole('button', { name: '新增追蹤號碼' })).toBeFocused();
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

  // An overseas number belongs to the group buy and is recorded on 到貨進度.
  await page.goto(`/manage/g/${id}/progress`);
  const overseas = page.getByTestId('tracking-numbers');
  await expect(overseas).toBeVisible();
  await expect(overseas.locator('[data-tracking]')).toHaveCount(1);
  await overseas.getByRole('button', { name: '新增追蹤號碼' }).click();
  await overseas.getByTestId('tracking-number').fill(OVERSEAS);
  await overseas.getByTestId('tracking-note').fill('空運');
  await overseas.getByTestId('tracking-form').getByRole('button', { name: '新增' }).click();
  await expect(overseas.locator('[data-tracking]')).toHaveCount(2);
  await expect(overseas.locator('[data-tracking]', { hasText: OVERSEAS })).toHaveCount(1);
  await expect(overseas.getByRole('heading', { name: '海外寄出的追蹤號碼' })).toBeVisible();
  expect(await seriousViolations(page)).toEqual([]);

  // The member sees the domestic number of the own order, never the overseas one.
  const memberContext = await browser.newContext({ baseURL });
  const member = await memberContext.newPage();
  await devLogin(member, 'user3', 'user');
  const answered = member.waitForResponse((r) => r.url().includes('GetMyGroupBuyOrder'));
  await member.goto(`/g/${id}/order`);
  const body = await (await answered).text();
  expect(body).toContain(DOMESTIC);
  expect(body).not.toContain(OVERSEAS);
  expect(body).not.toContain('EJ123456789JP'); // the seeded overseas number
  const mine = member.getByTestId('my-tracking');
  await expect(mine).toContainText(DOMESTIC);
  await expect(mine).toContainText('黑貓第 1 箱');
  await expect(mine.getByRole('button', { name: `複製追蹤號碼 ${DOMESTIC}` })).toBeVisible();
  await expect(member.locator('body')).not.toContainText(OVERSEAS);
  expect(await seriousViolations(member)).toEqual([]);
  await memberContext.close();
});
