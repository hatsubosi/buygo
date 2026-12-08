import { expect, test, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 2-10: /manage lists the group buys I manage. Signs in through the
// dev login as an organizer, makes two group buys through the API (Connect JSON
// over HTTP), and saves a screenshot at 390 and 1360 width under
// e2e/screenshots/. At 390 every group buy must be a card, not a table row.
// Needs the API started with BUYGO_DEV_LOGIN=true and `npm start` running.

const SETTINGS = {
  sourceCurrency: 'JPY',
  exchangeRate: '0.22',
  rounding: { method: 'ROUNDING_METHOD_CEIL', digit: 0 },
  pricingMode: 'PRICING_MODE_PER_ITEM',
  pickupTiming: 'PICKUP_TIMING_AT_ORDER',
  paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
  payment: { cashEnabled: true },
  pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
};

async function rpc(page: Page, origin: string, method: string, body: unknown) {
  const res = await page.request.post(`/api/buygo.v1.GroupBuyService/${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`2-10 manage list at ${width}px`, async ({ page, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const name = `organizer210-${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });

    // Sign in as an organizer; the dev login lands on /manage, which has nothing yet.
    const query = new URLSearchParams({ name, role: 'organizer', redirect: '/' });
    await page.goto(`/auth/dev/login?${query.toString()}`);
    await expect(page).toHaveURL(/\/$/);

    // An open group buy with a deadline, and a draft.
    const deadline = new Date(Date.now() + 15 * 24 * 3600 * 1000).toISOString();
    const open = (
      await rpc(page, origin, 'CreateGroupBuy', {
        settings: { title: '2026 冬季東京藥妝零食代購', deadline, ...SETTINGS },
      })
    ).groupBuy.id as string;
    await rpc(page, origin, 'AddProduct', {
      groupBuyId: open,
      product: { name: '隱形眼鏡', priceOriginal: '1200' },
    });
    await rpc(page, origin, 'UpdateGroupBuyStatus', { id: open, status: 'LIFECYCLE_STATUS_OPEN' });
    const draft = (
      await rpc(page, origin, 'CreateGroupBuy', {
        settings: { title: '2026 春季大阪代購', ...SETTINGS },
      })
    ).groupBuy.id as string;

    await page.goto('/manage');
    await expect(page.getByRole('heading', { name: '我經營的', level: 1 })).toBeVisible();
    const cards = page.getByTestId('group-buy-card');
    await expect(cards).toHaveCount(2);
    // Newest first.
    await expect(cards.nth(0)).toContainText('2026 春季大阪代購');
    await expect(cards.nth(0)).toContainText('草稿');
    await expect(cards.nth(1)).toContainText('2026 冬季東京藥妝零食代購');
    await expect(cards.nth(1)).toContainText('開放中');
    await expect(cards.nth(1)).toContainText('還有 14 天');
    for (let i = 0; i < 2; i++) {
      await expect(cards.nth(i)).toContainText('創建者');
      await expect(cards.nth(i)).toContainText('0 人 · 0 件');
      await expect(cards.nth(i)).toContainText('沒有');
    }
    await expect(cards.nth(0).getByRole('link', { name: /進入管理/ })).toHaveAttribute(
      'href',
      `/manage/g/${draft}/settings`,
    );
    await expect(cards.nth(1).getByRole('link', { name: /進入管理/ })).toHaveAttribute(
      'href',
      `/manage/g/${open}/settings`,
    );
    // Organizers can open a new group buy.
    await expect(page.getByRole('link', { name: '開新團購' })).toHaveAttribute(
      'href',
      '/manage/g/new',
    );
    // The board's 到貨進度 column is not built.
    await expect(page.getByText('到貨進度')).toHaveCount(0);

    if (width < 768) {
      // Phone: no table, no rows; each group buy is a boxed card with its fields stacked.
      await expect(page.locator('table')).toHaveCount(0);
      await expect(page.getByRole('row')).toHaveCount(0);
      for (let i = 0; i < 2; i++) {
        const card = cards.nth(i);
        const radius = await card.evaluate((el) => parseFloat(getComputedStyle(el).borderRadius));
        expect(radius).toBeGreaterThanOrEqual(10);
        const box = (await card.boundingBox())!;
        expect(box.width).toBeGreaterThan(width - 40);
        const nameBox = (await card.locator('.name').boundingBox())!;
        const ordersBox = (await card.locator('.cell').nth(1).boundingBox())!;
        const goBox = (await card.getByRole('link', { name: /進入管理/ }).boundingBox())!;
        expect(ordersBox.y).toBeGreaterThanOrEqual(nameBox.y + nameBox.height);
        expect(goBox.y).toBeGreaterThanOrEqual(ordersBox.y + ordersBox.height);
        await expect(card.locator('.cell').nth(1).locator('.label')).toBeVisible();
      }
    } else {
      // Desktop: one line per group buy, columns side by side under a header.
      await expect(page.locator('.cols')).toBeVisible();
      const nameBox = (await cards.nth(0).locator('.name').boundingBox())!;
      const ordersBox = (await cards.nth(0).locator('.cell').nth(1).boundingBox())!;
      expect(ordersBox.x).toBeGreaterThan(nameBox.x + nameBox.width);
    }

    // The old /manager address leads here, with the rest of the path.
    await page.goto('/manager');
    await expect(page).toHaveURL(/\/manage$/);
    await page.goto('/manager/event/create');
    await expect(page).toHaveURL(/\/manage\/event\/create$/);
    await page.goto('/manage');
    await expect(cards).toHaveCount(2);

    // Same full-height shot as 1-11: grow the window so fixed bars land at the bottom.
    await page.evaluate(() => window.scrollTo(0, 0));
    const full = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(height, full) });
    await page.screenshot({ path: `e2e/screenshots/2-10-manage-${width}.png` });
    await page.setViewportSize({ width, height });
    expect(await seriousViolations(page)).toEqual([]);
  });
}
