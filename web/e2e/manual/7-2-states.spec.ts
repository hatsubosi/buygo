import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2, part 2 (docs/ux-review.md C1-C4, 6-4, 7-6, 10-2, 18-3, 24-1):
// pages that are loading, cannot be read, or are not there. Every management
// page keeps the way back and its tabs, 再試一次 brings the name back too, and
// a missing one leaves only 我經營的. Reasons are the server's, and no number
// shows before it is known. Screenshots at 390 and 1360 go to
// e2e/screenshots/7-2/. Needs the dev login; makes its own data.

const REASON = '資料庫維護中，請稍後再試';
const DAY = 24 * 60 * 60 * 1000;

type State = 'ok' | 'loading' | 'error' | 'notfound';

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function shot(page: Page, name: string, width: number) {
  await page.mouse.move(0, 0);
  expect(await seriousViolations(page)).toEqual([]);
  const wide = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
  await page.screenshot({ path: `e2e/screenshots/7-2/${name}-${width}.png` });
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`7-2 loading, failing and missing pages at ${width}px`, async ({ page, baseURL }) => {
    test.setTimeout(240_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await page.goto(`/auth/dev/login?name=an-${stamp}&role=organizer&redirect=/`);
    await expect(page).toHaveURL(/\/$/);

    const payment = { cashEnabled: true };
    const deadline = new Date(Date.now() + 40 * DAY).toISOString();
    const title = `冬季零食 ${stamp}`;
    const g = (
      await rpc(page.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title,
          deadline,
          noticeText: '下單後不能退換。',
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment,
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交' }],
        },
      })
    ).groupBuy.id as string;
    const product = (
      await rpc(page.request, origin, 'GroupBuyService/AddProduct', {
        groupBuyId: g,
        product: { name: '白色戀人', priceOriginal: '1600', specs: [{ name: '' }] },
      })
    ).product;
    await rpc(page.request, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
      id: g,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    const contact = { platform: 'CONTACT_PLATFORM_LINE', handle: 'ming' };
    const order = (
      await rpc(page.request, origin, 'GroupBuyService/SaveMyOrder', {
        groupBuyId: g,
        items: [{ productId: product.id, specId: product.specs[0].id, quantity: 1 }],
        pickup: { type: 'PICKUP_TYPE_SELF' },
        contact,
        noticeAgreed: true,
      })
    ).order.id as string;
    const eventTitle = `桌遊聚會 ${stamp}`;
    const event = await rpc(page.request, origin, 'EventService/CreateEvent', {
      settings: {
        title: eventTitle,
        startTime: new Date(Date.now() + 50 * DAY).toISOString(),
        endTime: new Date(Date.now() + 50 * DAY + 4 * 60 * 60 * 1000).toISOString(),
        registrationDeadline: deadline,
        payment,
      },
      items: [{ name: '入場', price: 100 }],
    });
    const e = event.event.id as string;

    let state: State = 'ok';
    await page.route('**/api/buygo.v1.*/*', async (route) => {
      const method = route.request().url().split('/').pop();
      if (state === 'ok' || method === 'GetMe') return route.continue();
      if (state === 'loading') return; // never answered
      const body = { code: state === 'error' ? 'internal' : 'not_found', message: REASON };
      return route.fulfill({
        status: state === 'error' ? 500 : 404,
        contentType: 'application/json',
        body: JSON.stringify(body),
      });
    });

    const back = page.locator('a.back').filter({ visible: true });
    const tabs = page.locator('nav.tabs a');
    const pages = [
      ...['progress', 'progress/batch', 'orders', 'orders/new', `orders/${order}`].map((p) => [
        `/manage/g/${g}/${p}`,
        title,
      ]),
      ...[`orders/${order}/deliver`, 'payments', 'products', 'costs', 'settings'].map((p) => [
        `/manage/g/${g}/${p}`,
        title,
      ]),
      ...['registrations', 'payments', 'settings'].map((p) => [`/manage/e/${e}/${p}`, eventTitle]),
    ];
    const shots: Record<string, string> = {
      [`/manage/g/${g}/orders`]: 'C1-orders',
      [`/manage/g/${g}/payments`]: 'C1-payments',
      [`/manage/e/${e}/registrations`]: 'C1-registrations',
      [`/manage/g/${g}/orders/new`]: '24-1-new-order',
    };
    for (const [url, name] of pages) {
      await test.step(`C1, C3, C4 ${url}`, async () => {
        const file = shots[url];
        const tabCount = url.startsWith('/manage/g/') ? 6 : 3;
        const chips = page.locator('.chips .chip');
        if (file) {
          state = 'loading';
          await page.goto(url);
          await expect(page.locator('ui-skeleton').first()).toBeVisible();
          await expect(tabs).toHaveCount(tabCount);
          for (const text of await chips.allInnerTexts()) expect(text).not.toMatch(/\d/);
          await shot(page, `${file}-loading`, width);
        }
        state = 'error';
        await page.goto(url);
        await expect(page.getByText('讀取失敗', { exact: true })).toBeVisible();
        await expect(page.getByText(REASON)).toBeVisible();
        await expect(tabs).toHaveCount(tabCount);
        // Phones: a sub-page has only its own way back (H7).
        const sub = width < 768 && /batch|orders\/./.test(url);
        if (sub) {
          await expect(back).toHaveCount(1);
          await expect(back).toHaveText(url.endsWith('/batch') ? '到貨進度' : '訂單');
        } else {
          await expect(
            page.getByRole('link', { name: '我經營的' }).filter({ visible: true }).first(),
          ).toBeVisible();
        }
        await expect(page.getByRole('heading', { level: 1 })).toHaveCount(0);
        for (const text of await chips.allInnerTexts()) expect(text).not.toMatch(/\d/);
        if (file) await shot(page, `${file}-error`, width);

        const tabBar = page.locator('nav.tabs');
        const before = (await tabBar.boundingBox())?.y ?? 0;
        state = 'ok';
        await page.getByRole('button', { name: '再試一次' }).first().click();
        await expect(page.getByText(name, { exact: true }).first()).toBeAttached();
        if (!sub) await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
        // The name fills the room kept for it: the tabs stay where they were.
        expect(Math.abs(((await tabBar.boundingBox())?.y ?? 0) - before)).toBeLessThanOrEqual(2);
        await expect(page.getByText('讀取失敗', { exact: true })).toHaveCount(0);
        if (file) await shot(page, `${file}-retried`, width);

        state = 'notfound';
        await page.goto(url);
        await expect(page.locator('ui-not-found')).toBeVisible();
        await expect(tabs).toHaveCount(0);
        await expect(page.locator('a.back--only')).toBeVisible();
        await expect(back).toHaveCount(1);
        // Nothing to search or filter in a thing that is not there.
        await expect(page.locator('.chips, .ui-search')).toHaveCount(0);
        if (url.endsWith('/orders/new')) {
          await expect(page.getByText('找不到這個團購')).toBeVisible();
        }
        if (file) await shot(page, `${file}-notfound`, width);
      });
    }

    await test.step('C2 the product page and the check-in page have a way back', async () => {
      for (const [url, href, file] of [
        [`/g/${g}/p/${product.id}`, `/g/${g}`, 'C2-product'],
        ['/checkin/no-such-code', '/manage', 'C2-checkin'],
      ]) {
        for (const s of ['loading', 'error', 'notfound'] as const) {
          state = s;
          await page.goto(url);
          const shown = {
            loading: 'ui-skeleton',
            error: 'ui-load-error',
            notfound: 'ui-not-found',
          };
          await expect(page.locator(shown[s]).first()).toBeVisible();
          await expect(back).toHaveAttribute('href', href);
          await shot(page, `${file}-${s}`, width);
        }
      }
    });

    await test.step('6-4, 7-6 no steps until the group buy is read', async () => {
      for (const path of ['checkout', 'confirm']) {
        state = 'error';
        await page.goto(`/g/${g}/${path}`);
        await expect(page.locator('ui-load-error')).toBeVisible();
        await expect(page.locator('.steps')).toHaveCount(0);
        await expect(page.getByText('NT$0')).toHaveCount(0);
        await shot(page, `6-4-${path}-error`, width);
      }
    });

    await test.step('10-2 an event without items says so', async () => {
      state = 'ok';
      const empty = await rpc(page.request, origin, 'EventService/CreateEvent', {
        settings: {
          title: `還沒有項目 ${stamp}`,
          startTime: new Date(Date.now() + 50 * DAY).toISOString(),
          endTime: new Date(Date.now() + 51 * DAY).toISOString(),
          payment,
        },
      });
      // Opening needs an item, so only its managers can see this: a draft.
      await page.goto(`/e/${empty.event.id}`);
      await expect(page.getByText('這個活動還沒有項目')).toBeVisible();
      await shot(page, '10-2-no-items', width);
    });

    await test.step('18-3 favourites that cannot be read', async () => {
      state = 'ok';
      await page.route('**/ListFavoriteManagers', (route) =>
        route.fulfill({
          status: 500,
          contentType: 'application/json',
          body: JSON.stringify({ code: 'internal', message: 'internal error' }),
        }),
      );
      for (const [url, file] of [
        ['/manage/g/new', '18-3-new'],
        ['/manage/e/new', '18-3-new-event'],
        [`/manage/g/${g}/settings`, '18-3-settings'],
      ]) {
        await page.goto(url);
        const failed = page.getByTestId('favorites-failed');
        await expect(failed).toContainText('常用管理員讀取失敗');
        await failed.scrollIntoViewIfNeeded();
        await failed.evaluate((el) => el.scrollIntoView({ block: 'center' }));
        await shot(page, file, width);
      }
      await page.unroute('**/ListFavoriteManagers');
      await page.getByTestId('favorites-failed').getByRole('button', { name: '再試一次' }).click();
      await expect(page.getByTestId('favorites-failed')).toHaveCount(0);
    });
  });
}
