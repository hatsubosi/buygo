import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

import { seriousViolations } from '../a11y';

// Work item 3-13: /orders, the member's order list, at 1360 and 390 width.
// Real data: an organizer opens two group buys; one member orders from the
// first (collects at ordering, nothing paid: an amount due) and then from
// the second (collects at delivery: nothing to do), so by date the quiet
// order is the newest and only the server's todo-first rule can put the due
// one on top. A second, fresh member has no orders.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string, role: string, redirect = '/') {
  const query = new URLSearchParams({ name, role, redirect });
  await page.goto(`/auth/dev/login?${query.toString()}`);
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/3-13-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

async function openGroupBuy(
  request: APIRequestContext,
  origin: string,
  title: string,
  paymentTiming: string,
) {
  const id = (
    await rpc(request, origin, 'CreateGroupBuy', {
      settings: {
        title,
        deadline: new Date(Date.now() + 15 * DAY).toISOString(),
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        paymentTiming,
        payment: { cashEnabled: true },
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
      },
    })
  ).groupBuy.id as string;
  const product = (
    await rpc(request, origin, 'AddProduct', {
      groupBuyId: id,
      product: { name: '白色戀人', priceOriginal: '1490', specs: [{ name: '' }] },
    })
  ).product;
  await rpc(request, origin, 'UpdateGroupBuyStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  return { id, specId: product.specs[0].id as string };
}

async function order(
  request: APIRequestContext,
  origin: string,
  group: { id: string; specId: string },
  quantity: number,
) {
  await rpc(request, origin, 'SaveMyOrder', {
    groupBuyId: group.id,
    items: [{ specId: group.specId, quantity }],
    contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
    pickup: { type: 'PICKUP_TYPE_SELF' },
  });
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`3-13 orders list at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const dueTitle = `先收款的大阪團 ${stamp}`;
    const quietTitle = `出貨再收的韓國文具 ${stamp}`;

    await signIn(page, `浩子-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const dueGroup = await openGroupBuy(page.request, origin, dueTitle, 'PAYMENT_TIMING_AT_ORDER');
    const quietGroup = await openGroupBuy(
      page.request,
      origin,
      quietTitle,
      'PAYMENT_TIMING_AT_DELIVERY',
    );

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', '/');
    await order(ming.request, origin, dueGroup, 2);
    await order(ming.request, origin, quietGroup, 1);
    await ming.goto('/orders');

    await expect(ming.getByRole('heading', { level: 1, name: '我的訂單' })).toBeVisible();
    await expect(ming.getByRole('heading', { name: '團購 2' })).toBeVisible();
    // The order with an amount due comes first although the other one is newer.
    const cards = ming.locator('a.card');
    await expect(cards).toHaveCount(2);
    await expect(cards.nth(0)).toContainText(dueTitle);
    await expect(cards.nth(0)).toContainText('訂時先收：請付款 NT$640');
    await expect(cards.nth(0).getByTestId('todo-block')).toBeVisible();
    await expect(cards.nth(1)).toContainText(quietTitle);
    await expect(cards.nth(1)).toContainText('出貨時收款，現在不用付');
    await expect(cards.nth(1).getByTestId('todo-block')).toHaveCount(0);
    // The events part says 還沒有.
    await expect(ming.getByRole('heading', { name: '活動 0' })).toBeVisible();
    await expect(ming.locator('.events-empty')).toHaveText('還沒有');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'list', width, height);

    await cards.nth(0).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${dueGroup.id}/order$`));
    await context.close();
  });

  test(`3-13 orders list without orders at ${width}px`, async ({ page }) => {
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await signIn(page, `新人-${stamp}`, 'user', '/orders');

    await expect(page.getByRole('heading', { level: 1, name: '我的訂單' })).toBeVisible();
    await expect(page.getByText('還沒有訂單。')).toBeVisible();
    await expect(page.getByRole('link', { name: '去看開放中的團購' })).toBeVisible();
    await expect(page.locator('a.card')).toHaveCount(0);
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'empty', width, height);
  });
}
