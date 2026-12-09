import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 4-8: the frame of group-buy management. An organizer (dev login)
// opens a group buy with one product; a member orders and reports a cash
// payment, so the 付款 tab shows 1 pending (GetSpecSummary). At 390 width the
// tab bar is wider than the screen: it scrolls sideways and, scrolled to the
// right end, 設定 is fully in view. The products and settings pages open in
// the frame. Screenshots at 390 and 1360 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`
// (or E2E_STACK_URL and E2E_DEV_URL set to a compose stack's origin).

const TABS = ['到貨進度', '訂單', '付款', '商品', '費用與獲利', '設定'];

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
  await expect(page).toHaveURL(new RegExp(`${redirect}$`));
}

async function shot(page: Page, name: string, width: number) {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/4-8-${name}-${width}.png` });
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`4-8 management frame at ${width}px`, async ({ page, browser, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await signIn(page, `甲-${stamp}`, 'organizer');
    const title = '2026 冬季東京藥妝零食代購';
    const id = (
      await rpc(page.request, origin, 'CreateGroupBuy', {
        settings: {
          title,
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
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

    // A member orders and reports cash: one pending payment record.
    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await signIn(ming, `小明-${stamp}`, 'user');
    const order = (
      await rpc(ming.request, origin, 'SaveMyOrder', {
        groupBuyId: id,
        items: [{ specId: product.specs[0].id, quantity: 2 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
        pickup: { type: 'PICKUP_TYPE_SELF' },
      })
    ).order;
    await rpc(ming.request, origin, 'AddMyPayment', {
      orderId: order.id,
      payment: {
        method: 'PAYMENT_METHOD_CASH',
        amount: '640',
        paidAt: new Date(Date.now() - 60_000).toISOString(),
      },
    });
    await context.close();

    // The first tab: the head, then the six tabs in order, 付款 with its count.
    await page.goto(`/manage/g/${id}`);
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    const bar = page.getByRole('navigation', { name: '團購管理' });
    const links = bar.getByRole('link');
    await expect(links).toHaveText([
      TABS[0],
      TABS[1],
      /^付款\s*1\s*待確認$/,
      TABS[3],
      TABS[4],
      TABS[5],
    ]);
    await expect(links.nth(0)).toHaveAttribute('aria-current', 'page');
    // Phones have no bottom navigation inside management.
    await expect(page.getByRole('navigation', { name: '主要導覽' })).toHaveCount(0);

    const settingsTab = bar.getByRole('link', { name: '設定' });
    const sizes = () => bar.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth }));
    // Whether 設定 lies wholly inside the bar's visible box (fractional
    // widths leave up to half a pixel either way).
    const settingsShown = () =>
      settingsTab.evaluate((link) => {
        const l = link.getBoundingClientRect();
        const b = (link.parentElement as HTMLElement).getBoundingClientRect();
        return `${l.left >= b.left - 0.5 && l.right <= b.right + 0.5} (${l.left}-${l.right} in ${b.left}-${b.right})`;
      });
    if (width < 768) {
      const { scroll, client } = await sizes();
      expect(scroll, 'the tab bar is wider than the screen').toBeGreaterThan(client);
      // The page itself never scrolls sideways.
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
      expect(await settingsShown()).toMatch(/^false/);
      await shot(page, 'tabs-start', width);
      await bar.evaluate((el) => el.scrollTo({ left: el.scrollWidth }));
      await expect.poll(settingsShown).toMatch(/^true/);
      await shot(page, 'tabs-end', width);
    } else {
      expect(await settingsShown()).toMatch(/^true/);
      await shot(page, 'tabs', width);
    }
    expect(await seriousViolations(page)).toEqual([]);

    // The products page in the frame.
    await bar.getByRole('link', { name: '商品' }).click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/products$`));
    await expect(page.getByRole('heading', { name: '商品 1 項' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
    await expect(bar.getByRole('link', { name: '商品' })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    await shot(page, 'products', width);

    // The settings page in the frame; a saved title shows in the head at once.
    await bar.getByRole('link', { name: '設定' }).click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/settings$`));
    const titleField = page.getByLabel('標題', { exact: true });
    await expect(titleField).toHaveValue(title);
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    // Opening 設定 scrolls the bar so the active tab is in view.
    await expect.poll(settingsShown).toMatch(/^true/);
    await titleField.fill(`${title}（改）`);
    await page.getByRole('button', { name: '儲存', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name: `${title}（改）` })).toBeVisible();
    await shot(page, 'settings', width);
    expect(await seriousViolations(page)).toEqual([]);
  });
}
