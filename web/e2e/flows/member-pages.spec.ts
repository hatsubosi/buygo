import { expect, test } from '@playwright/test';
import { pageChecks } from './page-checks';
import { devLogin, openEventId, openGroupBuyId, resetSeed } from './seed-reset';

// Every page a member sees, in both colour sets, on a phone and on a computer.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET) and writes
// nothing afterwards, so the four runs see the same data. In the seed
// organizer1's 日本零食團購 is open, user2 has an order in it, and user5 has none;
// 週末桌遊聚會 is open, user2 has registered for it, and user5 has not.
//
// What is checked on each page is in page-checks.ts.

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
    test(`the member's pages at ${width}px, ${theme}`, async ({ browser, baseURL }, testInfo) => {
      test.setTimeout(300_000);
      // No choice is stored, so every page follows the device.
      const context = await browser.newContext({
        baseURL,
        viewport: { width, height },
        colorScheme: theme,
        timezoneId: 'Asia/Taipei',
      });
      const page = await context.newPage();

      const { check, open } = pageChecks(page, testInfo, theme);

      // A visitor.
      await open('/', 'visitor-home');
      await open(
        `/login?redirect=${encodeURIComponent(`/g/${groupBuy}`)}`,
        'login',
        '一起團購、一起報名',
      );
      await expect(page.getByTestId('destination')).toContainText('日本零食團購');
      await open(`/e/${event}`, 'visitor-event', '週末桌遊聚會');
      await open('/privacy', 'privacy', '隱私權政策');
      await open('/terms', 'terms', '服務條款');

      // A member with an order.
      await devLogin(page, 'user2', 'user');
      await check('home');
      // Moving to another page puts the focus on its heading.
      await page
        .getByRole('link', { name: '我的訂單', exact: true })
        .locator('visible=true')
        .first()
        .click();
      await expect(page).toHaveURL(/\/orders$/);
      await expect(page.getByRole('heading', { level: 1 })).toBeFocused();
      await check('orders', '我的訂單');
      await open(`/g/${groupBuy}`, 'group-buy', '日本零食團購');
      const product = await page.locator('a[href*="/p/"]').first().getAttribute('href');
      expect(product).toBeTruthy();
      await open(product ?? '', 'product');
      await open(`/g/${groupBuy}/order`, 'order');
      await page.getByRole('button', { name: '取貨 QR' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      await expect
        .poll(() =>
          page
            .getByTestId('pickup-qr')
            .locator('canvas')
            .evaluate((c: HTMLCanvasElement) => {
              const d = c.getContext('2d')?.getImageData(0, 0, c.width, c.height).data ?? [];
              let dark = 0;
              for (let i = 0; i < d.length; i += 4) if (d[i] < 80 && d[i + 3] > 0) dark++;
              return dark;
            }),
        )
        .toBeGreaterThan(1000);
      await expect(page.getByRole('dialog').getByRole('alert')).toHaveCount(0);
      await check('order-qr', undefined, 'dialog');
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await open(`/g/${groupBuy}/order/pay`, 'pay');
      // The event the member has registered for: the registration, its check-in
      // code, changing it (nothing is saved), and reporting a payment.
      await open(`/e/${event}`, 'event-registered', '週末桌遊聚會');
      await page.getByRole('button', { name: '報到 QR' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      // The code is really drawn: the drawing code comes as a chunk of its own,
      // and only the built site shows whether that chunk still hands it over.
      await expect
        .poll(() =>
          page
            .getByTestId('checkin-qr')
            .locator('canvas')
            .evaluate((c: HTMLCanvasElement) => {
              const d = c.getContext('2d')?.getImageData(0, 0, c.width, c.height).data ?? [];
              let dark = 0;
              for (let i = 0; i < d.length; i += 4) if (d[i] < 80 && d[i + 3] > 0) dark++;
              return dark;
            }),
        )
        .toBeGreaterThan(1000);
      await expect(page.getByRole('dialog').getByRole('alert')).toHaveCount(0);
      await check('event-qr', undefined, 'dialog');
      const download = page.waitForEvent('download');
      await page.getByRole('dialog').getByRole('button', { name: '存成圖片' }).click();
      expect((await download).suggestedFilename()).toMatch(/^報到QR.*\.png$/);
      await page.keyboard.press('Escape');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await page.getByRole('button', { name: '修改報名' }).click();
      await expect(page.getByRole('list', { name: '報名項目' })).toBeVisible();
      await check('event-revise', '週末桌遊聚會');
      await open(`/e/${event}/pay`, 'event-pay');
      await open('/me', 'profile', '個人');
      await page.getByText('登入方式', { exact: true }).click();
      await expect(page.getByText('已綁定', { exact: true }).first()).toBeVisible();
      await check('profile-login-methods', '個人');
      await open('/me/delete', 'delete', '刪除我的資料');

      // A member without an order walks the steps up to the last one, and sends nothing.
      await context.clearCookies();
      await devLogin(page, 'user5', 'user');
      await page.goto(`/g/${groupBuy}`);
      await page.getByRole('button', { name: /^增加/ }).first().click();
      await page
        .getByRole('button', { name: /^下一步/ })
        .locator('visible=true')
        .first()
        .click();
      await expect(page).toHaveURL(/\/(notice|checkout)$/);
      if (page.url().endsWith('/notice')) {
        await check('notice');
        await page.getByRole('checkbox').check();
        await page
          .getByRole('button', { name: '同意並繼續' })
          .locator('visible=true')
          .first()
          .click();
        await expect(page).toHaveURL(/\/checkout$/);
      }
      await expect(page.getByRole('radiogroup')).toBeVisible();
      await check('checkout');
      await page.getByRole('radio').first().check();
      await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
      await page.getByLabel('ID').fill('user5-line');
      await page
        .getByRole('button', { name: '下一步：確認送出' })
        .locator('visible=true')
        .first()
        .click();
      await expect(page).toHaveURL(/\/confirm$/);
      await expect(
        page.getByRole('button', { name: '送出訂單' }).locator('visible=true').first(),
      ).toBeVisible();
      await check('confirm');

      // The event before registering, and with an item picked. Nothing is sent.
      await open(`/e/${event}`, 'event', '週末桌遊聚會');
      await page.getByRole('checkbox', { name: '報名 午餐便當' }).check();
      await check('event-picked', '週末桌遊聚會');

      await context.close();
    });
  }
}
