import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openEventId, resetSeed } from './seed-reset';

// End-to-end flow 4: registering for an event where one item
// is full. Starts by resetting and re-seeding the database (E2E_SEED_RESET).
// In the seed organizer1's 週末桌遊聚會 is open with 入場 (300), 午餐便當 (150)
// and 紀念骰子 (80, capped at 2 seats and both taken by user1 and user2), two
// discount levels (2 items -50, 3 items -120), and three registrations, one
// with 入場 already marked as arrived. user4 has no registration.

test('flow 4: registering while one item is full', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  await page.setViewportSize({ width: 1360, height: 900 });
  await devLogin(page, 'user4', 'user');
  const id = await openEventId(page.request, origin);

  await page.goto(`/e/${id}`);
  await expect(page.getByRole('heading', { level: 1, name: '週末桌遊聚會' })).toBeVisible();
  const dice = page.getByTestId('event-item').filter({ hasText: '紀念骰子' });
  const entry = page.getByTestId('event-item').filter({ hasText: '入場' });
  const lunch = page.getByTestId('event-item').filter({ hasText: '午餐便當' });
  await expect(page.getByTestId('event-item')).toHaveCount(3);

  // The full item is blocked and says why; nothing else is.
  await expect(dice.getByText('已額滿')).toBeVisible();
  await expect(dice.getByText('上限 2，已報 2')).toBeVisible();
  await expect(dice.getByRole('checkbox')).toHaveCount(0);
  await expect(entry.getByText('已額滿')).toHaveCount(0);
  await expect(lunch.getByRole('checkbox', { name: '報名 午餐便當' })).toBeEnabled();
  expect(await seriousViolations(page)).toEqual([]);

  // The server refuses it as well, with the same reason, when asked directly.
  const items = (
    (await (
      await page.request.post('/api/buygo.v1.EventService/GetEvent', {
        headers: { Origin: origin, 'Content-Type': 'application/json' },
        data: { id },
      })
    ).json()) as { items: { id: string; name: string }[] }
  ).items;
  const diceId = items.find((i) => i.name === '紀念骰子')?.id;
  const direct = await page.request.post('/api/buygo.v1.EventService/SaveMyRegistration', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: {
      eventId: id,
      items: [{ eventItemId: diceId, quantity: 1 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'user4_line' },
    },
  });
  expect(direct.status()).toBe(429);
  expect(await direct.text()).toContain('名額不足，還剩 0 個');

  // 入場 and 午餐便當 are free: two items earn the 50 discount.
  await entry.getByRole('button', { name: '增加 入場' }).click();
  await lunch.getByRole('checkbox', { name: '報名 午餐便當' }).check();
  await expect(page.getByTestId('discount-hint')).toBeVisible();
  await expect(page.getByRole('region', { name: '報名摘要' })).toContainText('NT$400');
  await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await page.getByRole('textbox', { name: 'ID', exact: true }).fill('user4_line');
  await page.getByRole('button', { name: '報名', exact: true }).click();
  await expect(page.getByTestId('registered')).toContainText('你已報名');
  // The registration shows what was chosen; changing it still cannot take the full item.
  await expect(dice).toHaveCount(0);
  await page.getByRole('button', { name: '修改報名' }).click();
  await expect(dice.getByText('已額滿')).toBeVisible();
  await expect(dice.getByRole('checkbox')).toHaveCount(0);
  expect(await seriousViolations(page)).toEqual([]);

  // The organizer sees four registrations, one of them with 入場 marked arrived.
  await devLogin(page, 'organizer1', 'organizer');
  await page.goto(`/manage/e/${id}/registrations`);
  const table = page.getByTestId('registrations-table');
  await expect(table).toBeVisible();
  await expect(table.locator('tbody tr')).toHaveCount(4);
  await expect(table.locator('tbody tr', { hasText: 'user4' })).toContainText('LINE · user4_line');
  await expect(page.getByRole('button', { name: 'user1 入場 ×2，已到 1 / 2' })).toBeVisible();
  expect(await seriousViolations(page)).toEqual([]);
});
