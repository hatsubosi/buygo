import { expect, test } from '@playwright/test';
import { pageChecks } from './page-checks';
import { devLogin, openEventId, openGroupBuyId, resetSeed } from './seed-reset';

// Every page an organizer uses to run a group buy, the event pages built from
// the same pieces (settings, payments), and the access-token page, in both
// colour sets, on a phone and on a computer. Starts by resetting and
// re-seeding the database (E2E_SEED_RESET) and saves nothing afterwards, so
// the four runs see the same data. In the seed organizer1 runs 日本零食團購
// (with orders) and 週末桌遊聚會.
//
// What is checked on each page is in page-checks.ts. A page under the frame
// of a group buy or an event is named by its own h2; the frame holds the h1.

let groupBuy = '';
let event = '';

test.beforeAll(async ({ browser, baseURL }) => {
  resetSeed();
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await devLogin(page, 'organizer1', 'organizer');
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  groupBuy = await openGroupBuyId(page.request, origin);
  event = await openEventId(page.request, origin);
  await context.close();
});

for (const theme of ['light', 'dark'] as const) {
  for (const [width, height] of [
    [390, 844],
    [1360, 900],
  ]) {
    test(`the organizer's pages at ${width}px, ${theme}`, async ({
      browser,
      baseURL,
    }, testInfo) => {
      test.setTimeout(300_000);
      // No choice is stored, so every page follows the device.
      const context = await browser.newContext({
        baseURL,
        viewport: { width, height },
        colorScheme: theme,
        timezoneId: 'Asia/Taipei',
      });
      const page = await context.newPage();
      const { check, open, headingOf } = pageChecks(page, testInfo, theme);
      const g = `/manage/g/${groupBuy}`;
      const e = `/manage/e/${event}`;

      await devLogin(page, 'organizer1', 'organizer');
      await open('/manage', 'manage', '我經營的');

      // The tabs of a group buy. Moving to another tab puts the focus on its heading.
      await open(`${g}/progress`, 'progress', '到貨進度', 'under-a-frame');
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('日本零食團購');
      await page.getByRole('link', { name: /^訂單/ }).locator('visible=true').first().click();
      await expect(page).toHaveURL(/\/orders$/);
      await expect(headingOf('under-a-frame')).toBeFocused();
      await check('orders', '訂單', 'under-a-frame');
      // An order of someone else: its page to adjust, and the one to hand it over.
      const order = await page
        .locator(`a[href^="${g}/orders/"]:not([href$="/new"]):not([href$="/deliver"])`)
        .locator('visible=true')
        .first()
        .getAttribute('href');
      expect(order).toBeTruthy();
      await open(`${g}/payments`, 'payments', '付款', 'under-a-frame');
      await open(`${g}/products`, 'products', '商品', 'under-a-frame');
      await open(`${g}/costs`, 'costs', '費用與獲利', 'under-a-frame');
      await open(`${g}/settings`, 'settings', '團購設定', 'under-a-frame');

      // The pages under a tab.
      await open(`${g}/progress/batch`, 'batch', '整批推進狀態', 'under-a-frame');
      await open(order ?? '', 'adjust', undefined, 'under-a-frame');
      await open(`${order}/deliver`, 'deliver', undefined, 'under-a-frame');
      await open(`${g}/orders/new`, 'order-new', '替別人建單', 'under-a-frame');

      // A settings page folds its parts: opening one keeps the page in shape.
      await page.goto(`${g}/settings`);
      await page.locator('#pickup summary').click();
      await expect(page.getByRole('group', { name: '開放哪些取貨方式' })).toBeVisible();
      await check('settings-pickup', '團購設定', 'under-a-frame');

      await open('/manage/g/new', 'group-buy-new', '開新團購');

      // The event pages that share these pieces.
      await open(`${e}/payments`, 'event-payments', '付款', 'under-a-frame');
      await open(`${e}/settings`, 'event-settings', '活動設定', 'under-a-frame');
      await page.locator('#items summary').click();
      await expect(page.getByTestId('item-row').first()).toBeVisible();
      await check('event-settings-items', '活動設定', 'under-a-frame');
      await open('/manage/e/new', 'event-new', '開新活動');

      await open('/me/tokens', 'tokens', '存取權杖');

      await context.close();
    });
  }
}
