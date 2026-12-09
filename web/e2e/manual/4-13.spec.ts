import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 4-13: 費用、分攤、重新計價與獲利. Mia orders one sweater and Kai two;
// Mia's NT$390 is recorded as paid in cash. The organizer opens
// /manage/g/:id/costs, records a NT$300 關稅 shared by goods amount, sees the
// estimate, confirms the share, reloads and checks the confirmed table against
// the amounts at confirmation; Mia's order page then shows 應補. The share is
// cancelled and the cost deleted. Finally the quote rate goes up and the
// re-price dialog shows both goods totals. Screenshots go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`
// (or E2E_STACK_URL and E2E_DEV_URL set to a compose stack's origin).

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

async function shot(page: Page, name: string, width = 1360) {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/4-13-${name}-${width}.png`, fullPage: true });
}

async function member(
  browser: Browser,
  baseURL: string | undefined,
  origin: string,
  name: string,
  groupBuyId: string,
  specId: string,
  quantity: number,
) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  const saved = await rpc(page.request, origin, 'SaveMyOrder', {
    groupBuyId,
    items: [{ specId, quantity }],
    contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
    pickup: { type: 'PICKUP_TYPE_SELF' },
  });
  return { orderId: saved.order.id as string, page, context };
}

test('4-13 costs, a confirmed share, re-pricing and profit', async ({ page, browser, baseURL }) => {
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
        pickupOptions: [
          { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
          { type: 'PICKUP_TYPE_HOME', fee: 120 },
        ],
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
  const mia = await member(browser, baseURL, origin, `Mia-${stamp}`, id, spec, 1);
  const kai = await member(browser, baseURL, origin, `Kai-${stamp}`, id, spec, 2);
  await kai.context.close();
  await rpc(page.request, origin, 'AddOrderPayment', {
    orderId: mia.orderId,
    payment: {
      method: 'PAYMENT_METHOD_CASH',
      amount: '390',
      paidAt: new Date(Date.now() - 60_000).toISOString(),
    },
  });
  await mia.page.goto(`/g/${id}/order`);
  await expect(mia.page.getByText('已付清').first()).toBeVisible();

  // --- The page: pricing locked by the orders (GB-17), no costs yet ---
  await page.goto(`/manage/g/${id}/costs`);
  await expect(page.getByTestId('pricing-mode')).toBeDisabled();
  await expect(page.getByText('已經有人下單，計價方式不能改')).toBeVisible();
  await expect(page.getByText('還沒有費用')).toBeVisible();
  await expect(page.getByText('自取 0、宅配 120')).toBeVisible();
  await expect(page.getByTestId('rate-note')).toHaveText('還沒填實際結匯匯率，暫用報價匯率');
  await expect(page.getByText('商品（依 0.2）')).toBeVisible();

  // --- Record a 關稅 shared by goods amount: an estimate first ---
  await page.getByRole('button', { name: '新增費用' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByTestId('cost-kind').selectOption({ label: '關稅' });
  await dialog.getByTestId('cost-name').fill('關稅');
  await dialog.getByTestId('cost-amount').fill('300');
  await dialog.getByTestId('cost-shared').check();
  await shot(page, 'cost-dialog');
  await dialog.getByRole('button', { name: '新增', exact: true }).click();
  await expect(dialog).toBeHidden();
  const row = page.getByTestId('costs-table').locator('tbody tr', { hasText: '關稅' });
  await expect(row).toContainText('NT$300');
  await expect(row).toContainText('預估中');
  const preview = page.locator('section', { hasText: '關稅 NT$300 的預估分攤' });
  await expect(preview).toBeVisible();
  await expect(preview.getByTestId('preview-total')).toHaveText('約 300');
  await expect(preview).toContainText(`Mia-${stamp}`);
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'preview');

  // --- 確定分攤 asks again, then the confirmed table ---
  await preview.getByRole('button', { name: '確定分攤' }).click();
  await expect(dialog).toContainText('確定「關稅」的分攤？');
  await dialog.getByRole('button', { name: '確定分攤' }).click();
  await expect(dialog).toBeHidden();
  const confirmed = page.locator('section', { hasText: '關稅 NT$300 的分攤' });
  await expect(confirmed).toContainText('已確定分攤');
  const amounts = async () =>
    confirmed
      .locator('tbody tr')
      .evaluateAll((rows) =>
        rows.map((r) => Array.from(r.children).map((c) => c.textContent?.trim() ?? '')),
      );
  const atConfirm = await amounts();
  expect(atConfirm).toEqual([
    [`Kai-${stamp}`, '200'],
    [`Mia-${stamp}`, '100'],
  ]);
  await expect(confirmed.getByTestId('confirmed-total')).toHaveText('300');
  await expect(row.getByRole('button')).toHaveText(['取消分攤']);

  // --- Reload: the same amounts, from ListCosts ---
  await page.reload();
  await expect(confirmed.getByTestId('confirmed-total')).toHaveText('300');
  expect(await amounts()).toEqual(atConfirm);
  await expect(page.locator('section', { hasText: '的預估分攤' })).toHaveCount(0);
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'confirmed');

  // --- Mia had paid in full: now 應補 her share ---
  await mia.page.goto(`/g/${id}/order`);
  await expect(mia.page.getByText('應補').first()).toBeVisible();
  await expect(mia.page.getByText('NT$100').first()).toBeVisible();
  await shot(mia.page, 'member-due');
  await mia.context.close();

  // --- 取消分攤, then 刪除 ---
  await row.getByRole('button', { name: '取消分攤' }).click();
  await dialog.getByRole('button', { name: '取消分攤' }).click();
  await expect(dialog).toBeHidden();
  await expect(confirmed).toHaveCount(0);
  await expect(row).toContainText('預估中');
  await row.getByRole('button', { name: '刪除 關稅' }).click();
  await dialog.getByRole('button', { name: '刪除', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('還沒有費用')).toBeVisible();

  // --- A new quote rate, then re-pricing shows both goods totals ---
  await page.getByTestId('pricing-rate').fill('0.21');
  await page.getByTestId('pricing-actual').fill('0.19');
  await page.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(page.getByText('已儲存計價與匯率')).toBeVisible();
  await expect(page.getByTestId('rate-note')).toHaveCount(0);
  await expect(page.getByText('商品（依 0.19）')).toBeVisible();
  await page.getByRole('button', { name: '以目前匯率重新計價所有訂單' }).click();
  await expect(dialog).toContainText('把所有訂單改用報價匯率 0.21');
  await expect(dialog.getByTestId('reprice-people')).toHaveText('2 人');
  const totals = (await dialog.getByTestId('reprice-totals').textContent())?.trim() ?? '';
  expect(totals).toMatch(/^1,170 → [\d,]+$/);
  expect(totals).not.toBe('1,170 → 1,170');
  await expect(dialog.getByTestId('reprice-table')).toContainText(`Mia-${stamp}`);
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'reprice');
  await dialog.getByTestId('reprice-apply').click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('已重新計價')).toBeVisible();

  // --- A phone ---
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await expect(page.getByRole('heading', { name: '獲利試算' })).toBeVisible();
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'page', 390);
});
