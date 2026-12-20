import { expect, test } from '@playwright/test';
import { pageChecks } from './page-checks';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// Every page a member sees, in both colour sets, on a phone and on a computer.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET) and writes
// nothing afterwards, so the four runs see the same data. In the seed
// organizer1's 日本零食團購 is open, user2 has an order in it, and user5 has none.
//
// What is checked on each page is in page-checks.ts.

let groupBuy = '';

test.beforeAll(async ({ browser, baseURL }) => {
  resetSeed();
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await devLogin(page, 'organizer1', 'organizer');
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  groupBuy = await openGroupBuyId(page.request, origin);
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
      await open(`/g/${groupBuy}/order/pay`, 'pay');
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

      await context.close();
    });
  }
}
