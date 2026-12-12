import { create, toBinary, type DescMessage, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

import {
  GetMyOrdersResponseSchema,
  ListGroupBuysResponseSchema,
} from '../../src/app/core/api/gen/buygo/v1/groupbuy_pb';
import {
  GetHomeFeaturedResponseSchema,
  GetMyTodosResponseSchema,
} from '../../src/app/core/api/gen/buygo/v1/user_pb';
import { seriousViolations } from '../a11y';

// Work item 3-12: the home page in its three cases, at 1360 and 390 width.
// 1. Featured (real data): an organizer opens a group buy that closes in 3
//    hours, 小明 orders from it, and the home page shows his todo and an
//    amber countdown on the featured group buy.
// 2. Nothing open, and 3. a fresh site: the shared dev database always has
//    open group buys, so these two answer the home page's four RPCs with
//    stubs (binary Connect, as the app sends) and keep the rest real.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;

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
  await page.screenshot({ path: `e2e/screenshots/3-12-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

/** Answers one RPC with `message`, encoded the way the app's transport reads it. */
async function stub<D extends DescMessage>(
  page: Page,
  method: string,
  schema: D,
  message: MessageInitShape<D>,
) {
  await page.route(`**/api/buygo.v1.${method}`, (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/proto',
      body: Buffer.from(toBinary(schema, create(schema, message))),
    }),
  );
}

const ago = (days: number) => timestampFromDate(new Date(Date.now() - days * DAY));

const CLOSED = [
  {
    id: 'closed-osaka',
    status: 3,
    effectiveStatus: 3,
    productCount: 3,
    creator: { displayName: '小安' },
    settings: { title: '2026 秋季大阪藥妝代購', deadline: ago(5) },
  },
  {
    id: 'closed-seoul',
    status: 3,
    effectiveStatus: 3,
    productCount: 22,
    creator: { displayName: '小安' },
    settings: { title: '9 月首爾美妝代購', deadline: ago(40) },
  },
];

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`3-12 home with a featured group buy at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const title = `今晚截止的零食團 ${stamp}`;

    await signIn(page, `浩子-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const id = (
      await rpc(page.request, origin, 'CreateGroupBuy', {
        settings: {
          title,
          deadline: new Date(Date.now() + 3 * HOUR).toISOString(),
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
      await rpc(page.request, origin, 'AddProduct', {
        groupBuyId: id,
        product: { name: '白色戀人', priceOriginal: '1490', specs: [{ name: '' }] },
      })
    ).product;
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', '/');
    await rpc(ming.request, origin, 'SaveMyOrder', {
      groupBuyId: id,
      items: [{ specId: product.specs[0].id, quantity: 2 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });
    await ming.goto('/');

    await expect(ming.getByRole('heading', { level: 1 })).toHaveText(
      /現在有 \d+ 個團購(、\d+ 個活動)?開放中/,
    );
    await expect(ming.getByText(`小明-${stamp}，`)).toBeVisible();
    // His todo: nothing paid yet on an order that collects at ordering.
    const todo = ming.locator(`a.todo[href="/g/${id}/order"]`);
    await expect(todo).toContainText(title);
    await expect(todo).toContainText(/尚未付款 NT\$640/);
    // The featured one closes first; under 24 hours it is amber with 即將截止.
    const hero = ming.getByTestId('hero');
    await expect(hero).toContainText('即將截止');
    await expect(ming.getByTestId('countdown')).toHaveText(/^剩 \d+ 小時 \d+ 分$/);
    await expect(ming.getByTestId('countdown')).toHaveCSS('color', 'rgb(251, 191, 36)');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'featured', width, height);
    await context.close();
  });

  test(`3-12 home with nothing open at ${width}px`, async ({ page }) => {
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await signIn(page, `小明-${stamp}`, 'user', '/profile');
    await stub(page, 'UserService/GetHomeFeatured', GetHomeFeaturedResponseSchema, {});
    await stub(page, 'GroupBuyService/ListGroupBuys', ListGroupBuysResponseSchema, {
      groupBuys: CLOSED,
      pageInfo: { total: 2 },
    });
    await stub(page, 'UserService/GetMyTodos', GetMyTodosResponseSchema, {
      todos: [{ kind: 2, groupBuyId: 'closed-osaka', title: '2026 秋季大阪藥妝代購', amount: 85n }],
    });
    await stub(page, 'GroupBuyService/GetMyOrders', GetMyOrdersResponseSchema, {
      orders: [
        {
          id: 'o1',
          groupBuyId: 'closed-osaka',
          items: [{ quantity: 3, status: 2 }],
          summary: { status: 2, payable: 1065n, confirmedAmount: 980n, difference: 85n },
        },
      ],
      pageInfo: { total: 1 },
    });
    await page.goto('/');

    await expect(page.getByRole('heading', { name: '目前沒有開放中的團購或活動' })).toBeVisible();
    await expect(page.getByText('你有 1 張訂單要補款 NT$85。')).toBeVisible();
    await expect(page.getByRole('link', { name: '看我的訂單進度' })).toBeVisible();
    await expect(page.getByRole('heading', { name: '之前的團購' })).toBeVisible();
    await expect(page.getByRole('link', { name: /2026 秋季大阪藥妝代購/ })).toContainText(
      '我訂了 3 件 · 部分付款，應補 NT$85',
    );
    await expect(page.getByRole('link', { name: /9 月首爾美妝代購/ })).toContainText('已截止');
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'empty', width, height);
  });

  test(`3-12 home on a fresh site at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await stub(page, 'UserService/GetHomeFeatured', GetHomeFeaturedResponseSchema, {});
    await stub(page, 'GroupBuyService/ListGroupBuys', ListGroupBuysResponseSchema, {
      pageInfo: { total: 0 },
    });
    await page.goto('/');

    await expect(page.getByRole('heading', { name: '目前沒有開放中的團購或活動' })).toBeVisible();
    await expect(page.getByText('有新的團購開放時會出現在這裡。')).toBeVisible();
    await expect(page.getByRole('heading', { name: '之前的團購' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: '看我的訂單進度' })).toHaveCount(0);
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'fresh', width, height);
  });
}
