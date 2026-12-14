import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

import { seriousViolations } from '../a11y';

// Work item 7-2d (OR-19): every order in 我的訂單 carries its group buy's status
// and deadline, so the list tags archived group buys too and never asks for
// ListGroupBuys. Real API: an organizer opens three group buys, a member orders
// from each, then one is closed and one archived. /orders must show 「已封存」,
// 「已截止」 and 「開放中 · 還有 …」, and send no ListGroupBuys request.
// Screenshots at 390 and 1360 go to e2e/screenshots/7-2d/.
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
  await page.screenshot({ path: `e2e/screenshots/7-2d/${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

async function openGroupBuy(request: APIRequestContext, origin: string, title: string) {
  const id = (
    await rpc(request, origin, 'CreateGroupBuy', {
      settings: {
        title,
        deadline: new Date(Date.now() + 15 * DAY).toISOString(),
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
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

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`7-2d order list tags at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const titles = {
      open: `開放中的團購 ${stamp}`,
      closed: `已截止的團購 ${stamp}`,
      archived: `已封存的團購 ${stamp}`,
    };

    await signIn(page, `浩子-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const groups = {
      open: await openGroupBuy(page.request, origin, titles.open),
      closed: await openGroupBuy(page.request, origin, titles.closed),
      archived: await openGroupBuy(page.request, origin, titles.archived),
    };

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', '/');
    for (const group of Object.values(groups)) {
      await rpc(ming.request, origin, 'SaveMyOrder', {
        groupBuyId: group.id,
        items: [{ specId: group.specId, quantity: 1 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
        pickup: { type: 'PICKUP_TYPE_SELF' },
      });
    }
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id: groups.closed.id,
      status: 'LIFECYCLE_STATUS_CLOSED',
    });
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id: groups.archived.id,
      status: 'LIFECYCLE_STATUS_ARCHIVED',
    });

    const listCalls: string[] = [];
    ming.on('request', (r) => {
      if (r.url().includes('ListGroupBuys')) listCalls.push(r.url());
    });
    await ming.goto('/orders');

    await expect(ming.getByRole('heading', { name: '團購 3' })).toBeVisible();
    const tagOf = (title: string) =>
      ming.locator('a.card', { hasText: title }).locator('.card__head ui-tag');
    await expect(tagOf(titles.archived)).toHaveText('已封存');
    await expect(tagOf(titles.closed)).toHaveText('已截止');
    await expect(tagOf(titles.open)).toContainText('開放中 · 還有');
    await ming.waitForLoadState('networkidle');
    expect(listCalls, 'the page never asks for ListGroupBuys').toEqual([]);
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'tags', width, height);

    // GB-06: the member still opens the archived order and reports a payment.
    const archived = ming.locator('a.card', { hasText: titles.archived });
    await archived.click();
    await expect(ming.getByTestId('locked')).toContainText('已封存，無法修改或取消訂單');
    await expect(ming.locator('[data-alert]')).toHaveCount(0);
    await expect(ming.getByRole('button', { name: '修改取貨方式' })).toHaveCount(0);
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'archived-order', width, height);
    await ming.getByRole('link', { name: '新增一筆付款紀錄' }).click();
    await ming.getByRole('button', { name: '送出' }).click();
    await expect(ming.getByTestId('payment')).toContainText('待確認');
    await ming.goto(`/g/${groups.archived.id}`);
    await expect(ming.getByText('無法再下單')).toBeVisible();
    await shot(ming, 'archived-shop', width, height);
    // Someone without an order still gets nothing.
    const guest = await (await browser.newContext({ baseURL })).newPage();
    await guest.goto(`/g/${groups.archived.id}`);
    await expect(guest.getByText('找不到這個團購')).toBeVisible();
    await guest.context().close();
    await context.close();
  });
}
