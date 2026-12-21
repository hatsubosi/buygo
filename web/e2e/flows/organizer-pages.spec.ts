import { expect, test } from '@playwright/test';
import { pageChecks } from './page-checks';
import { devLogin, myCheckinCode, openEventId, openGroupBuyId, resetSeed } from './seed-reset';

// Every page an organizer uses to run a group buy and an event (the roster and
// the page a check-in code opens included), and the access-token page, in both
// colour sets, on a phone and on a computer. Starts by resetting and
// re-seeding the database (E2E_SEED_RESET) and saves nothing afterwards, so
// the four runs see the same data. In the seed organizer1 runs 日本零食團購
// (with orders) and 週末桌遊聚會, which user1 has registered for.
//
// What is checked on each page is in page-checks.ts. A page under the frame
// of a group buy or an event is named by its own h2; the frame holds the h1.

let groupBuy = '';
let event = '';
let checkinCode = '';

test.beforeAll(async ({ browser, baseURL }) => {
  resetSeed();
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await devLogin(page, 'organizer1', 'organizer');
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  groupBuy = await openGroupBuyId(page.request, origin);
  event = await openEventId(page.request, origin);
  // A check-in code is given to its owner only, so user1 reads it.
  await context.clearCookies();
  await devLogin(page, 'user1', 'user');
  checkinCode = await myCheckinCode(page.request, origin, event);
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
      // There is no camera to open here: 掃報到碼 shows what it says then.
      await context.addInitScript(() => {
        navigator.mediaDevices.getUserMedia = () =>
          Promise.reject(new DOMException('no camera', 'NotFoundError'));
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
      // One spec: a number of the table opens the panel on it (a row, on a phone, a sheet).
      if (width >= 900) {
        await page
          .getByTestId('progress-table')
          .getByRole('button', { name: /在下單完成的 \d+ 件$/ })
          .first()
          .click();
        await expect(page.getByTestId('move-say')).toHaveText(
          /把 下單完成 的 \d+ 件，改成 海外抵達/,
        );
        await check('progress-number', '到貨進度', 'under-a-frame');
      } else {
        await page.getByTestId('progress-cards').locator('button.spec').first().click();
        await expect(page.getByRole('dialog')).toBeVisible();
        await expect(page.getByTestId('move-say')).toBeVisible();
        await check('progress-sheet', undefined, 'dialog');
        await page.keyboard.press('Escape');
        await expect(page.getByRole('dialog')).toHaveCount(0);
      }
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
      // A start pressed on the route: the next status is chosen and its specs are listed.
      await page.getByRole('button', { name: /起點：下單完成，\d+ 件$/ }).click();
      await expect(page.getByTestId('move-say')).toHaveText(/把 下單完成 的 \d+ 件，改成 海外抵達/);
      await expect(page.getByTestId('spec-name').locator('visible=true').first()).toBeVisible();
      await check('batch-start', '整批推進狀態', 'under-a-frame');
      await open(order ?? '', 'adjust', undefined, 'under-a-frame');
      await open(`${order}/deliver`, 'deliver', undefined, 'under-a-frame');
      await open(`${g}/orders/new`, 'order-new', '替別人建單', 'under-a-frame');

      // A settings page folds its parts: opening one keeps the page in shape.
      await page.goto(`${g}/settings`);
      await page.locator('#pickup summary').click();
      await expect(page.getByRole('group', { name: '開放哪些取貨方式' })).toBeVisible();
      await check('settings-pickup', '團購設定', 'under-a-frame');

      await open('/manage/g/new', 'group-buy-new', '開新團購');

      // The tabs of an event. The roster, then its dialogs (nothing is saved).
      await open(`${e}/registrations`, 'registrations', '報名與出席', 'under-a-frame');
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('週末桌遊聚會');
      const roster = page.getByTestId('registrations-table');
      await expect(roster.getByTestId('registration').first()).toBeVisible();
      await page.getByRole('button', { name: /^user1 .*修改報名$/ }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      await check('registration-edit', undefined, 'dialog');
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await page.getByRole('button', { name: '付款紀錄 user1' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      await check('registration-payments', undefined, 'dialog');
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      // 掃報到碼 with no camera: the panel says so, and 回名單 closes it.
      await page.getByTestId('scan-open').locator('visible=true').click();
      await expect(page.getByTestId('scan-finder')).toHaveAttribute('data-camera', 'off', {
        timeout: 15_000,
      });
      // The panel fades in: it is looked at once it is fully there.
      await expect(page.getByRole('dialog')).toHaveCSS('opacity', '1');
      await check('scan-no-camera', '掃報到碼', 'dialog');
      await page.getByTestId('scan-close').click();
      await expect(page.getByRole('dialog')).toHaveCount(0);
      // The page a check-in code opens: the person's name is its heading.
      await open(`/checkin/${checkinCode}`, 'checkin', 'user1');
      await expect(page.getByTestId('attendance-card').first()).toBeVisible();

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
