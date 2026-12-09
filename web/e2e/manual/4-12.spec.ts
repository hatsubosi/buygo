import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 4-12: 付款確認. Three members order a sweater: Mia and Kai report
// a transfer each, 小白 has none. The organizer opens /manage/g/:id/payments,
// confirms Mia's record and rejects Kai's with a reason; each member's own
// order page shows the status (and the reason). Then a cash payment recorded
// for 小白 overpays him, so he appears under 「應退」 with the 開啟訂單 link.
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
  await page.screenshot({ path: `e2e/screenshots/4-12-${name}-${width}.png`, fullPage: true });
}

/** Signs a member in, orders `quantity` sweaters and optionally reports a transfer. */
async function member(
  browser: Browser,
  baseURL: string | undefined,
  origin: string,
  name: string,
  groupBuyId: string,
  specId: string,
  report?: string,
) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  const saved = await rpc(page.request, origin, 'SaveMyOrder', {
    groupBuyId,
    items: [{ specId, quantity: 1 }],
    contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
    pickup: { type: 'PICKUP_TYPE_SELF' },
  });
  const orderId = saved.order.id as string;
  if (report) {
    await rpc(page.request, origin, 'AddMyPayment', {
      orderId,
      payment: {
        method: 'PAYMENT_METHOD_TRANSFER',
        accountLast5: report,
        amount: '390',
        paidAt: new Date(Date.now() - 3_600_000).toISOString(),
      },
    });
  }
  return { orderId, page, context };
}

test('4-12 confirming and rejecting payments, and 應退', async ({ page, browser, baseURL }) => {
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
        payment: { cashEnabled: true, transferEnabled: true, transferInstructions: '822-123' },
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
  await rpc(page.request, origin, 'UpdateGroupBuyStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  const spec = heat.specs[0].id as string;
  const mia = await member(browser, baseURL, origin, `Mia-${stamp}`, id, spec, '31842');
  const kai = await member(browser, baseURL, origin, `Kai-${stamp}`, id, spec, '40217');
  const bai = await member(browser, baseURL, origin, `小白-${stamp}`, id, spec);
  await bai.context.close();

  // --- 待確認 is the default ---
  await page.goto(`/manage/g/${id}/payments`);
  const cards = page.getByTestId('payment-cards');
  await expect(cards.locator('.card')).toHaveCount(2);
  await expect(page.getByRole('button', { name: '待確認 2' })).toHaveAttribute(
    'aria-pressed',
    'true',
  );
  await expect(page.getByRole('button', { name: '未付清 3' })).toBeVisible();
  await expect(page.getByRole('button', { name: '應退 0' })).toBeVisible();
  await expect(page.getByRole('button', { name: '全部 3' })).toBeVisible();
  const miaCard = cards.locator('.card', { hasText: `Mia-${stamp}` });
  await expect(miaCard).toContainText('應付 NT$390・已付 NT$0');
  await expect(miaCard).toContainText('後五碼 31842');
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'pending');

  // --- 確認 Mia's record, 退回 Kai's with a reason ---
  await miaCard.getByRole('button', { name: `確認 Mia-${stamp} 的 NT$390` }).click();
  await expect(miaCard).toContainText('已付清');
  await expect(miaCard.getByRole('link', { name: /開啟訂單/ })).toHaveAttribute(
    'href',
    `/manage/g/${id}/orders/${mia.orderId}`,
  );
  await expect(page.getByRole('button', { name: '待確認 1' })).toBeVisible();
  const kaiCard = cards.locator('.card', { hasText: `Kai-${stamp}` });
  await kaiCard.getByRole('button', { name: `退回 Kai-${stamp} 的 NT$390` }).click();
  await page.getByRole('dialog').locator('textarea').fill('金額對不上');
  await shot(page, 'reject');
  await page.getByRole('dialog').getByRole('button', { name: '退回', exact: true }).click();
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(kaiCard).toContainText('尚未付款');
  await expect(kaiCard.getByRole('button', { name: /^確認/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '待確認 0' })).toBeVisible();
  // The cards stay until the list is read again.
  await expect(cards.locator('.card')).toHaveCount(2);
  await page.getByRole('button', { name: '待確認 0' }).click();
  await expect(page.getByText('沒有待確認的付款')).toBeVisible();

  // The group buy's 付款 tab no longer shows a pending badge.
  await expect(page.getByRole('link', { name: /^付款/ })).not.toContainText('待確認');

  // --- The members see the decisions ---
  await mia.page.goto(`/g/${id}/order`);
  await expect(mia.page.getByTestId('payment').first()).toContainText('已確認');
  await kai.page.goto(`/g/${id}/order`);
  const kaiPayment = kai.page.getByTestId('payment').first();
  await expect(kaiPayment).toContainText('已退回');
  await expect(kaiPayment).toContainText('退回原因：金額對不上');
  await mia.context.close();
  await kai.context.close();

  // --- A recorded cash payment overpays 小白: he shows up under 應退 ---
  await rpc(page.request, origin, 'AddOrderPayment', {
    orderId: bai.orderId,
    payment: {
      method: 'PAYMENT_METHOD_CASH',
      amount: '500',
      paidAt: new Date(Date.now() - 60_000).toISOString(),
    },
  });
  await page.goto(`/manage/g/${id}/payments`);
  await expect(page.getByRole('button', { name: '應退 1' })).toBeVisible();
  await page.getByRole('button', { name: '應退 1' }).click();
  await expect(cards.locator('.card')).toHaveCount(1);
  const baiCard = cards.locator('.card', { hasText: `小白-${stamp}` });
  await expect(baiCard).toContainText('溢付・應退 NT$110');
  await expect(baiCard).toContainText('應付 NT$390・已付 NT$500');
  await expect(baiCard.getByRole('button')).toHaveCount(0);
  await expect(baiCard.getByRole('link', { name: /開啟訂單/ })).toHaveAttribute(
    'href',
    `/manage/g/${id}/orders/${bai.orderId}`,
  );
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'overpaid');
  await page.getByRole('button', { name: '全部 3' }).click();
  await expect(cards.locator('.card')).toHaveCount(3);
  await shot(page, 'all');

  // --- A phone ---
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/manage/g/${id}/payments`);
  await page.getByRole('button', { name: '全部 3' }).click();
  await expect(cards.locator('.card')).toHaveCount(3);
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'all', 390);
});
