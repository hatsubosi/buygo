import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 4-11: 以人為單位出貨. 小明 (2 cookies in Taiwan, 1 sweater still
// overseas), Mia (1 cookie in Taiwan) and 阿華 (1 sweater overseas) order, in
// that order. The organizer delivers 小明 (the sweater cannot be ticked), is
// jumped to Mia, delivers her and lands back on the list because nobody is
// left. Then 阿華's sweater is handed over with 海外交付 and becomes 發送完成.
// Screenshots at 1360 and 390 go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`
// (or E2E_STACK_URL and E2E_DEV_URL set to a compose stack's origin).

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const service = path.includes('/') ? path : `GroupBuyService/${path}`;
  const res = await request.post(`/api/buygo.v1.${service}`, {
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

async function shot(page: Page, name: string, width = 1360) {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/4-11-${name}-${width}.png`, fullPage: true });
}

/** Signs a member in (creating them) and returns their page; order is optional. */
async function member(
  browser: Browser,
  baseURL: string | undefined,
  origin: string,
  name: string,
  groupBuyId: string,
  items?: { specId: string; quantity: number }[],
) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  const id = (await rpc(page.request, origin, 'UserService/GetMe', {})).me.id as string;
  if (items) {
    await rpc(page.request, origin, 'SaveMyOrder', {
      groupBuyId,
      items,
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });
  }
  return { id, page, context };
}

async function advance(
  page: Page,
  origin: string,
  groupBuyId: string,
  from: string,
  to: string,
  lines: { specId: string; quantity: number }[],
) {
  await rpc(page.request, origin, 'AdvanceStatus', {
    groupBuyId,
    fromStatus: `ORDER_ITEM_STATUS_${from}`,
    toStatus: `ORDER_ITEM_STATUS_${to}`,
    lines,
  });
}

test('4-11 delivering to one person at a time', async ({ page, browser, baseURL }) => {
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const stamp = `${Date.now()}`;
  await page.setViewportSize({ width: 1360, height: 900 });
  await signIn(page, `安-${stamp}`, 'organizer');
  const id = (
    await rpc(page.request, origin, 'CreateGroupBuy', {
      settings: {
        title: '2026 秋季大阪藥妝代購',
        sourceCurrency: 'JPY',
        exchangeRate: '0.2',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        payment: {
          cashEnabled: true,
          transferEnabled: true,
          transferInstructions: '822-123456789012',
        },
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' }],
      },
    })
  ).groupBuy.id as string;
  const heat = (
    await rpc(page.request, origin, 'AddProduct', {
      groupBuyId: id,
      product: { name: 'HEATTECH 圓領長袖', priceOriginal: '1950', specs: [{ name: '黑 M' }] },
    })
  ).product;
  const cookie = (
    await rpc(page.request, origin, 'AddProduct', {
      groupBuyId: id,
      product: { name: '白色戀人 18 枚入', priceOriginal: '1600', specs: [{ name: '' }] },
    })
  ).product;
  await rpc(page.request, origin, 'UpdateGroupBuyStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  const m = heat.specs[0].id as string;
  const c = cookie.specs[0].id as string;
  // Orders are allocated by order time, so the order of creation matters.
  const ming = await member(browser, baseURL, origin, `小明-${stamp}`, id, [
    { specId: c, quantity: 2 },
    { specId: m, quantity: 1 },
  ]);
  const mia = await member(browser, baseURL, origin, `Mia-${stamp}`, id, [
    { specId: c, quantity: 1 },
  ]);
  const hua = await member(browser, baseURL, origin, `阿華-${stamp}`, id, [
    { specId: m, quantity: 1 },
  ]);
  for (const who of [ming, mia, hua]) await who.context.close();
  const listed = (
    await rpc(page.request, origin, 'ListGroupBuyOrders', {
      groupBuyId: id,
      query: '',
      page: { limit: 100, offset: 0 },
    })
  ).orders as { id: string; user: { id: string } }[];
  const orderOf = (userId: string) => listed.find((o) => o.user.id === userId)?.id ?? '';
  const idOf = { ming: orderOf(ming.id), mia: orderOf(mia.id), hua: orderOf(hua.id) };
  const all = [
    { specId: c, quantity: 3 },
    { specId: m, quantity: 2 },
  ];
  await advance(page, origin, id, 'UNORDERED', 'ORDERED', all);
  await advance(page, origin, id, 'ORDERED', 'ARRIVED_OVERSEAS', all);
  await advance(page, origin, id, 'ARRIVED_OVERSEAS', 'SHIPPED_OVERSEAS', [
    { specId: c, quantity: 3 },
  ]);
  await advance(page, origin, id, 'SHIPPED_OVERSEAS', 'ARRIVED_DOMESTIC', [
    { specId: c, quantity: 3 },
  ]);

  // --- 小明: the sweater is overseas and cannot be ticked ---
  await page.goto(`/manage/g/${id}/orders`);
  await page
    .locator('tbody tr', { hasText: `小明-${stamp}` })
    .getByRole('link', { name: '出貨' })
    .click();
  await expect(page).toHaveURL(new RegExp(`/orders/${idOf.ming}/deliver$`));
  await expect(page.getByTestId('deliver-title')).toHaveText(`交給小明-${stamp}`);
  const cookieRow = page.locator('[data-item]', { hasText: '白色戀人' });
  const sweaterRow = page.locator('[data-item]', { hasText: 'HEATTECH' });
  await expect(cookieRow.getByRole('checkbox')).toBeChecked();
  await expect(sweaterRow.getByRole('checkbox')).toBeDisabled();
  await expect(sweaterRow).toContainText('還沒到台灣，現在不能交給他');
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 2 件為發送完成');
  await expect(page.getByTestId('deliver-next')).toHaveText(
    '下一位：Mia-' + stamp + '（1 件已到國內）',
  );
  await expect(page.getByTestId('deliver-due')).toHaveText('NT$1,030');
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'deliver');

  // The toggle shows the overseas note and is not saved over a reload.
  const ask = page.getByRole('button', { name: '他在海外直接拿貨？' });
  await ask.click();
  await expect(sweaterRow.getByRole('checkbox')).toBeEnabled();
  await expect(sweaterRow).toContainText('海外交付');
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'deliver-overseas');
  await page.reload();
  await expect(ask).toBeVisible();
  await expect(sweaterRow.getByRole('checkbox')).toBeDisabled();

  // 記一筆收款 lowers the amount due.
  await page.getByRole('button', { name: '記一筆收款' }).click();
  await page.getByRole('dialog').getByTestId('pay-method').selectOption({ label: '現金' });
  await page.getByRole('dialog').getByTestId('pay-amount').fill('50');
  await page.getByRole('dialog').getByRole('button', { name: '記下收款' }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(page.getByTestId('deliver-due')).toHaveText('NT$980');

  // --- Deliver 小明: the page says so, Mia comes when asked for ---
  await page.getByTestId('deliver-submit').click();
  const done = page.getByTestId('deliver-done');
  await expect(done.getByRole('heading')).toHaveText(`已出貨給小明-${stamp}`);
  await expect(page).toHaveURL(new RegExp(`/orders/${idOf.ming}/deliver$`));
  await expect(done.getByRole('heading')).toBeFocused();
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'deliver-done');
  await done.getByRole('link', { name: `下一位：Mia-${stamp}（1 件）` }).click();
  await expect(page).toHaveURL(new RegExp(`/orders/${idOf.mia}/deliver$`));
  await expect(page.getByTestId('deliver-title')).toHaveText(`交給Mia-${stamp}`);
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 1 件為發送完成');
  await expect(page.getByTestId('deliver-next')).toHaveCount(0);
  // Nothing of hers is overseas, so there is nothing to ask.
  await expect(ask).toHaveCount(0);
  await shot(page, 'deliver-next');

  // --- Deliver Mia: nobody is left ---
  await page.getByTestId('deliver-submit').click();
  await expect(done).toContainText('沒有其他有貨可出的人');
  await done.getByRole('link', { name: '回訂單列表' }).click();
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));

  // --- 阿華: the sweater is only overseas; 海外交付 hands it over ---
  await page.goto(`/manage/g/${id}/orders/${idOf.hua}/deliver`);
  await expect(page.getByTestId('deliver-title')).toHaveText(`交給阿華-${stamp}`);
  await expect(page.getByRole('checkbox')).toBeDisabled();
  await expect(page.getByTestId('deliver-submit')).toBeDisabled();
  await ask.click();
  await page.getByRole('checkbox').check();
  await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 1 件為發送完成');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'deliver-overseas', 390);
  await page.getByTestId('deliver-submit').click();
  await expect(done.getByRole('heading')).toHaveText(`已出貨給阿華-${stamp}`);
  await done.getByRole('link', { name: '回訂單列表' }).click();
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));

  // The sweater is 發送完成 on 阿華's order; 小明's sweater is untouched.
  await page.goto(`/manage/g/${id}/orders/${idOf.hua}`);
  await expect(page.locator('[data-item]', { hasText: 'HEATTECH' }).locator('ui-tag')).toHaveText(
    '發送完成',
  );
  await page.goto(`/manage/g/${id}/orders/${idOf.ming}`);
  await expect(page.locator('[data-item]', { hasText: 'HEATTECH' }).locator('ui-tag')).toHaveText(
    '海外抵達',
  );
  await expect(page.locator('[data-item]', { hasText: '白色戀人' }).locator('ui-tag')).toHaveText(
    '發送完成',
  );
});
