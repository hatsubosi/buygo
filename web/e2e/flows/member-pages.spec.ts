import { expect, test, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// Every page a member sees, in both colour sets, on a phone and on a computer.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET) and writes
// nothing afterwards, so the four runs see the same data. In the seed
// organizer1's 日本零食團購 is open, user2 has an order in it, and user5 has none.
//
// On each page: the colour set follows the device, the page has its heading
// (so it is not a not-found card, an error or a page still loading), nothing
// scrolls sideways, a bar fixed to the bottom does not cover the end of the
// page, and axe finds nothing serious. A full-page picture of each goes to
// the test's output folder.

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

/** How far the end of the page's content reaches under a bar fixed to the bottom, in px. */
function coveredAtTheEnd(page: Page): Promise<number> {
  return page.evaluate(() => {
    window.scrollTo(0, document.documentElement.scrollHeight);
    const fixed = (el: Element) => getComputedStyle(el).position === 'fixed';
    const underFixed = (el: Element) => {
      for (let e: Element | null = el; e; e = e.parentElement) if (fixed(e)) return true;
      return false;
    };
    const bars = Array.from(document.querySelectorAll('body *')).filter((el) => {
      const r = el.getBoundingClientRect();
      return fixed(el) && r.height > 0 && r.height < innerHeight / 2 && r.bottom >= innerHeight - 1;
    });
    if (bars.length === 0) return 0;
    const top = Math.min(...bars.map((el) => el.getBoundingClientRect().top));
    const texts = Array.from(document.querySelectorAll('main *')).filter(
      (el) =>
        !underFixed(el) &&
        el.getClientRects().length > 0 &&
        Array.from(el.childNodes).some(
          (n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim(),
        ),
    );
    const end = Math.max(0, ...texts.map((el) => el.getBoundingClientRect().bottom));
    return Math.max(0, Math.round(end - top));
  });
}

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

      const check = async (name: string, heading?: string | RegExp) => {
        const h1 = page.getByRole('heading', { level: 1 });
        await expect(h1, name).toBeVisible();
        if (heading) await expect(h1, name).toHaveText(heading);
        await expect(page.locator('ui-skeleton'), name).toHaveCount(0);
        await expect(page.locator('ui-not-found, ui-load-error'), name).toHaveCount(0);
        await expect(page.locator('html'), name).toHaveAttribute('data-theme', theme);
        await page.screenshot({ path: testInfo.outputPath(`${name}.png`), fullPage: true });
        const sideways = await page.evaluate(
          () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
        );
        expect(sideways, `${name}: sideways scroll`).toBe(0);
        expect(await seriousViolations(page), name).toEqual([]);
        expect(await coveredAtTheEnd(page), `${name}: covered by the bottom bar`).toBe(0);
      };
      const open = async (path: string, name: string, heading?: string | RegExp) => {
        await page.goto(path);
        await check(name, heading);
      };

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
