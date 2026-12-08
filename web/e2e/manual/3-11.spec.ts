import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 3-11: my order, choosing the pickup later, reporting payments.
// An organizer (甲, dev login) opens a group buy that chooses the pickup
// after arrival, takes transfers and cash, and has a note on each pickup
// option. 小明 orders over the API, then on /g/:id/order chooses 宅配 before
// anything arrived and sees it with its note; reports two payments, edits
// one, deletes one; and cancels the order. Screenshots at 1360 and 390
// width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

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
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/3-11-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`3-11 my order at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;

    await signIn(page, `甲-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const id = (
      await rpc(page.request, origin, 'CreateGroupBuy', {
        settings: {
          title: '9 月首爾美妝代購',
          deadline: new Date(Date.now() + 10 * DAY).toISOString(),
          sourceCurrency: 'KRW',
          exchangeRate: '0.024',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          pickupTiming: 'PICKUP_TIMING_AT_ARRIVAL',
          payment: {
            cashEnabled: true,
            transferEnabled: true,
            transferInstructions: '玉山銀行（808）\n戶名：小安\n轉帳帳號：0123-456-789',
          },
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_HOME', fee: 120, note: '黑貓宅急便' },
          ],
        },
      })
    ).groupBuy.id as string;
    const mask = (
      await rpc(page.request, origin, 'AddProduct', {
        groupBuyId: id,
        product: { name: '玻尿酸保濕面膜 10 入', priceOriginal: '12500', specs: [{ name: '' }] },
      })
    ).product;
    const sun = (
      await rpc(page.request, origin, 'AddProduct', {
        groupBuyId: id,
        product: { name: '防曬乳 50ml', priceOriginal: '15000', specs: [{ name: '' }] },
      })
    ).product;
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', `/g/${id}`);
    await expect(ming).toHaveURL(new RegExp(`/g/${id}$`));
    await rpc(ming.request, origin, 'SaveMyOrder', {
      groupBuyId: id,
      items: [
        { specId: mask.specs[0].id, quantity: 2 },
        { specId: sun.specs[0].id, quantity: 1 },
      ],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
    });

    // The order before anything arrived: no pickup yet, but the way to choose one is there.
    await ming.goto(`/g/${id}/order`);
    await expect(ming.getByRole('heading', { name: '9 月首爾美妝代購' })).toBeVisible();
    await expect(ming.getByText('商品 · 3 件')).toBeVisible();
    await expect(ming.getByTestId('pickup-line')).toHaveText(/還沒選/);
    await expect(ming.locator('[data-alert="pickup"]')).toHaveCount(0);
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'order', width, height);

    // Choose 宅配 before arrival (PK-04); every option shows the organizer's note.
    await ming.getByRole('button', { name: '選取貨方式' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order\\?pickup=choose$`));
    await expect(ming.locator('label.option', { hasText: '自取' })).toContainText('面交（限雙北）');
    const home = ming.locator('label.option', { hasText: '宅配' });
    await expect(home).toContainText('黑貓宅急便');
    await expect(home).toContainText('+NT$120');
    await home.click();
    await ming.getByRole('button', { name: '儲存取貨方式' }).click();
    await expect(ming.getByText('請填寫地址')).toBeVisible();
    await ming.getByLabel('地址').fill('台北市中山區松江路 1 號');
    await ming.getByLabel('收件人姓名').fill('王小明');
    await ming.getByLabel('手機').fill('0912-345-678');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'pickup', width, height);
    await ming.getByRole('button', { name: '儲存取貨方式' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    await expect(ming.getByTestId('pickup-line')).toContainText('宅配 · 台北市中山區松江路 1 號');
    await expect(ming.getByTestId('pickup-line')).toContainText('（黑貓宅急便）');
    await expect(ming.getByText('宅配運費')).toBeVisible();

    // Report a transfer: the instructions show, the amount starts at what is due.
    await ming.getByRole('link', { name: '回報付款' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order/pay$`));
    await expect(ming.getByText('轉帳帳號：0123-456-789')).toBeVisible();
    const due = await rpc(ming.request, origin, 'GetMyGroupBuyOrder', { groupBuyId: id });
    await expect(ming.getByLabel('金額（NT$）')).toHaveValue(due.order.summary.difference);
    await ming.getByLabel('你的轉帳帳號後五碼').fill('402');
    await ming.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(ming.getByText('後五碼是五個數字')).toBeVisible();
    await ming.getByLabel('你的轉帳帳號後五碼').fill('40217');
    await ming.getByLabel('金額（NT$）').fill('500');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'pay', width, height);
    await ming.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));

    // A second one, in cash.
    await ming.getByRole('link', { name: '新增一筆付款紀錄' }).click();
    await ming.getByRole('button', { name: '現金' }).click();
    await expect(ming.getByLabel('你的轉帳帳號後五碼')).toHaveCount(0);
    await ming.getByLabel('金額（NT$）').fill('300');
    await ming.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    const payments = ming.getByTestId('payment');
    await expect(payments).toHaveCount(2);
    await expect(payments.filter({ hasText: '待確認' })).toHaveCount(2);

    // Edit the transfer to 520.
    await ming.getByRole('link', { name: '修改 轉帳 · 後五碼 40217 NT$500' }).click();
    await expect(ming.getByLabel('你的轉帳帳號後五碼')).toHaveValue('40217');
    await ming.getByLabel('金額（NT$）').fill('520');
    await ming.getByRole('button', { name: '儲存修改' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    await expect(payments.filter({ hasText: '後五碼 40217' })).toContainText('NT$520');

    // Delete the cash one, after confirming.
    await ming.getByRole('button', { name: '刪除 現金 NT$300' }).click();
    const dialog = ming.getByRole('dialog');
    await expect(dialog).toContainText('刪除這筆付款紀錄？');
    await dialog.getByRole('button', { name: '刪除' }).click();
    await expect(payments).toHaveCount(1);
    await expect(payments.first()).toContainText('NT$520');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'order-paid', width, height);

    const server = (await rpc(ming.request, origin, 'GetMyGroupBuyOrder', { groupBuyId: id }))
      .order;
    expect(server.payments).toHaveLength(1);
    expect(server.payments[0]).toMatchObject({
      method: 'PAYMENT_METHOD_TRANSFER',
      accountLast5: '40217',
      amount: '520',
      status: 'PAYMENT_RECORD_STATUS_PENDING',
    });
    expect(server.pickup).toMatchObject({ type: 'PICKUP_TYPE_HOME', recipientName: '王小明' });
    expect(server.pickupNote).toBe('黑貓宅急便');

    // Cancel the order, after confirming.
    await ming.getByRole('button', { name: '取消訂單' }).click();
    await expect(dialog).toContainText('取消這張訂單？');
    await dialog.getByRole('button', { name: '取消訂單' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}$`));
    await expect(ming.getByText('已取消訂單')).toBeVisible();
    const after = await rpc(ming.request, origin, 'GetMyGroupBuyOrder', { groupBuyId: id });
    expect(after.order).toBeUndefined();
    await context.close();
  });
}
