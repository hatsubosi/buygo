import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 4-10: 訂單, 調整訂單 and 替別人建單. An organizer (dev login) opens
// a group buy; 小明 orders a sweater, 阿華 orders cookies that get ordered.
// The organizer adds cookies to 小明's order with 加入其他商品, adds an
// adjustment and edits it, records two payments and turns one confirmed
// payment into 已退回; 小明's own order page must show the same 應付. Then
// part of 阿華's cookies fail, an order is created for 小芸 (who has none),
// and /orders/new with 小明's ID opens his order instead.
// Screenshots at 1360 (and the adjust page at 390) go to e2e/screenshots/.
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
  await page.screenshot({ path: `e2e/screenshots/4-10-${name}-${width}.png`, fullPage: true });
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

/** Clicks the stepper's + (the last button) inside `scope` n times. */
async function plus(scope: ReturnType<Page['locator']>, n: number) {
  for (let i = 0; i < n; i++) await scope.locator('ui-stepper button').last().click();
}

test('4-10 orders, adjusting an order and creating one for someone', async ({
  page,
  browser,
  baseURL,
}) => {
  // Four browser contexts each load the whole app before signing in; alone this
  // takes 10-15 s, but one run on a busy machine hit the 30 s default while a
  // member's dev login was still loading (2026-12-09).
  test.setTimeout(90_000);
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
  const ming = await member(browser, baseURL, origin, `小明-${stamp}`, id, [
    { specId: m, quantity: 1 },
  ]);
  const hua = await member(browser, baseURL, origin, `阿華-${stamp}`, id, [
    { specId: c, quantity: 3 },
  ]);
  const yun = await member(browser, baseURL, origin, `小芸-${stamp}`, id);
  await hua.context.close();
  await yun.context.close();
  // 阿華's cookies are ordered, so they can be marked as failed.
  await rpc(page.request, origin, 'AdvanceStatus', {
    groupBuyId: id,
    fromStatus: 'ORDER_ITEM_STATUS_UNORDERED',
    toStatus: 'ORDER_ITEM_STATUS_ORDERED',
    lines: [{ specId: c, quantity: 3 }],
  });

  // --- The list ---
  await page.goto(`/manage/g/${id}/orders`);
  const table = page.getByTestId('orders-table');
  await expect(table.locator('tbody tr')).toHaveCount(2);
  await expect(page.getByRole('button', { name: '全部 2' })).toBeVisible();
  const mingRow = table.locator('tbody tr', { hasText: `小明-${stamp}` });
  await expect(mingRow).toContainText('面交（限雙北）');
  // Nothing has arrived in Taiwan: 出貨 is disabled with the reason.
  await expect(mingRow.getByRole('button', { name: '出貨' })).toBeDisabled();
  await expect(mingRow.getByRole('button', { name: '出貨' })).toHaveAttribute(
    'title',
    '沒有已到國內的商品',
  );
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'list');

  // --- 加入其他商品 on 小明's order ---
  await mingRow.getByRole('link', { name: '調整訂單' }).click();
  await expect(page.getByTestId('order-title')).toHaveText(`調整小明-${stamp}的訂單`);
  const mingUrl = page.url();
  await page.getByRole('button', { name: '加入其他商品' }).click();
  const dialog = page.getByRole('dialog');
  await plus(dialog.locator(`[data-spec="${c}"]`), 2);
  await shot(page, 'add-products');
  await dialog.getByRole('button', { name: '加入 2 件' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.locator(`[data-spec="${c}"]`)).toContainText('白色戀人 18 枚入');
  await page.getByTestId('save-order').click();
  await expect(page.getByText('已儲存')).toBeVisible();
  await expect(page.getByTestId('save-order')).toBeDisabled();
  // 1 × 390 + 2 × 320
  await expect(page.getByTestId('payable')).toHaveText('NT$1,030');

  // --- An adjustment, then editing it ---
  await page.getByTestId('adj-label').fill('包材');
  await page.getByTestId('adj-amount').fill('30');
  await page.getByRole('button', { name: '新增' }).click();
  const adjustment = page.locator('[data-adjustment]', { hasText: '包材' });
  await expect(adjustment).toContainText('NT$30');
  await adjustment.getByRole('button', { name: '編輯' }).click();
  await expect(page.getByTestId('adj-amount')).toHaveValue('30');
  await page.getByTestId('adj-label').fill('老客戶折讓');
  await page.getByTestId('adj-amount').fill('-50');
  await page.getByRole('button', { name: '儲存修改' }).click();
  await expect(page.locator('[data-adjustment]')).toHaveCount(1);
  await expect(page.locator('[data-adjustment]')).toContainText('老客戶折讓');
  await expect(page.locator('[data-adjustment]')).toContainText('-NT$50');
  await expect(page.getByTestId('payable')).toHaveText('NT$980');

  // --- Two recorded payments; one confirmed payment goes back to 已退回 ---
  for (const amount of ['500', '300']) {
    await page.getByRole('button', { name: '記一筆收款' }).click();
    await page.getByRole('dialog').getByTestId('pay-method').selectOption({ label: '現金' });
    await page.getByRole('dialog').getByTestId('pay-amount').fill(amount);
    if (amount === '500') await shot(page, 'record-payment');
    await page.getByRole('dialog').getByRole('button', { name: '記下收款' }).click();
    await expect(page.getByRole('dialog')).toBeHidden();
  }
  const cash500 = page.locator('[data-payment]', { hasText: '現金 NT$500' });
  await expect(cash500).toContainText('已確認');
  await cash500.getByRole('button', { name: '退回' }).click();
  await page.getByRole('dialog').locator('textarea').fill('記錯金額');
  await shot(page, 'reject-payment');
  await page.getByRole('dialog').getByRole('button', { name: '退回' }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(cash500).toContainText('已退回');
  await expect(cash500).toContainText('退回原因：記錯金額');
  await expect(cash500.getByRole('button', { name: '確認' })).toBeVisible();
  await expect(page.getByTestId('difference')).toHaveText('應補 NT$680');
  const payable = (await page.getByTestId('payable').textContent())?.trim();
  expect(payable).toBe('NT$980');
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'adjust');

  // The member sees the same amount due.
  await ming.page.goto(`/g/${id}/order`);
  await expect(ming.page.locator('.amounts.total .line.strong dd')).toHaveText(payable ?? '');
  await expect(ming.page.getByTestId('difference')).toContainText('NT$680');
  await ming.context.close();

  // --- Part of 阿華's cookies fail ---
  await page.goto(`/manage/g/${id}/orders`);
  await table
    .locator('tbody tr', { hasText: `阿華-${stamp}` })
    .getByRole('link', { name: '調整訂單' })
    .click();
  const cookieLine = page.locator('[data-item]', { hasText: '白色戀人' });
  await cookieLine.getByRole('button', { name: '標為失敗' }).click();
  const fail = page.getByRole('dialog');
  await expect(fail).toContainText('失敗不能復原，這些數量不再算錢');
  await expect(fail.locator('ui-stepper input')).toHaveValue('3');
  await fail.locator('ui-stepper button').first().click();
  await fail.locator('ui-stepper button').first().click();
  await shot(page, 'fail-item');
  await fail.getByRole('button', { name: '標記 1 件失敗' }).click();
  await expect(fail).toBeHidden();
  const tagged = (label: string) =>
    page.locator('[data-item]', {
      has: page.locator('ui-tag', { hasText: new RegExp(`^${label}$`) }),
    });
  await expect(tagged('失敗')).toContainText('×1');
  await expect(tagged('下單完成')).toContainText('×2');
  await expect(page.getByTestId('payable')).toHaveText('NT$640');

  // --- An order for 小芸, who has none ---
  await page.goto(`/manage/g/${id}/orders/new`);
  await expect(page.getByText('請對方在個人頁複製使用者 ID 給你')).toBeVisible();
  await page.getByTestId('lookup-id').fill(yun.id);
  await page.getByRole('button', { name: '查詢' }).click();
  await expect(page.getByTestId('order-title')).toHaveText(`替小芸-${stamp}建單`);
  await expect(page.getByText('對方尚未同意注意事項')).toHaveCount(0);
  await page.getByTestId('contact-platform').selectOption({ label: 'LINE' });
  await page.getByTestId('contact-handle').fill('yun-line');
  await page.getByRole('button', { name: '加入其他商品' }).click();
  await plus(page.getByRole('dialog').locator(`[data-spec="${m}"]`), 1);
  await page.getByRole('dialog').getByRole('button', { name: '加入 1 件' }).click();
  await shot(page, 'new-order');
  await page.getByTestId('save-order').click();
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders/[0-9a-f-]{36}$`));
  await expect(page.getByTestId('order-title')).toHaveText(`調整小芸-${stamp}的訂單`);
  await expect(page.getByText('已建立訂單')).toBeVisible();
  await expect(page.locator(`[data-spec="${m}"]`)).toContainText('HEATTECH');

  // --- /orders/new for someone who has an order opens it ---
  await page.goto(`/manage/g/${id}/orders/new`);
  await page.getByTestId('lookup-id').fill(ming.id);
  await page.getByRole('button', { name: '查詢' }).click();
  await expect(page).toHaveURL(mingUrl);
  await expect(page.getByText('他已經有訂單，已幫你打開')).toBeVisible();
  await expect(page.getByTestId('order-title')).toHaveText(`調整小明-${stamp}的訂單`);

  // The list now has three orders.
  await page.goto(`/manage/g/${id}/orders`);
  await expect(page.getByRole('button', { name: '全部 3' })).toBeVisible();

  // The adjust page on a phone.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(mingUrl);
  await expect(page.getByTestId('payable')).toHaveText('NT$980');
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'adjust', 390);
});
