import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2, part 1 (docs/ux-review.md C18, C19, 6-2, 7-2, 7-3): paying
// and cancelling. A member orders, reports part of the amount, then the rest:
// nothing asks them to pay again until the organizer sends a report back. The
// organizer sees the waiting report before collecting on the spot. Changing
// an order names no amount, and taking every quantity away is 取消訂單, asked
// first. Screenshots at 390 and 1360 go to e2e/screenshots/7-2/.
// Needs the dev login; makes its own group buy, event and people.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string, role: string) {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

/** The whole page, its bottom bar at the bottom; a dialog keeps the window's height. */
async function shot(page: Page, name: string, width: number, height: number) {
  await page.waitForLoadState('networkidle');
  await page.mouse.move(0, 0); // a toast under the pointer stays
  await expect(page.locator('.ui-toast')).toHaveCount(0, { timeout: 10_000 });
  await expect(page.locator('ui-skeleton')).toHaveCount(0);
  expect(await seriousViolations(page)).toEqual([]);
  if ((await page.getByRole('dialog').count()) === 0) {
    await page.evaluate(() => window.scrollTo(0, 0));
    const full = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(height, full) });
  }
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.waitForTimeout(300);
  await page.screenshot({ path: `e2e/screenshots/7-2/${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

const payment = { cashEnabled: true, transferEnabled: true, transferInstructions: '玉山（808）' };
const cash = (amount: number) => ({
  method: 'PAYMENT_METHOD_CASH',
  amount,
  paidAt: new Date(Date.now() - 60_000).toISOString(),
});

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`7-2 paying and cancelling an order at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(180_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const title = `冬季零食 ${stamp}`;
    await page.setViewportSize({ width, height });
    await signIn(page, `甲-${stamp}`, 'organizer');
    const g = 'GroupBuyService/';
    const id = (
      await rpc(page.request, origin, `${g}CreateGroupBuy`, {
        settings: {
          title,
          // Later than the seed's, so home lists it as a card and not as the featured one.
          deadline: new Date(Date.now() + 40 * DAY).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment,
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_HOME', fee: 120, note: '黑貓宅急便' },
          ],
        },
      })
    ).groupBuy.id as string;
    await rpc(page.request, origin, `${g}AddProduct`, {
      groupBuyId: id,
      product: { name: '白色戀人', priceOriginal: '1600', specs: [{ name: '' }] },
    });
    await rpc(page.request, origin, `${g}UpdateGroupBuyStatus`, {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user');
    const next = ming.getByRole('button', { name: /^下一步/ }).filter({ visible: true });
    const alert = (kind: string) => ming.locator(`[data-alert="${kind}"]`);

    // 6-2: before a pickup is chosen the bar shows the goods only.
    await ming.goto(`/g/${id}`);
    await ming.getByRole('button', { name: '增加 白色戀人' }).click();
    await ming.getByRole('button', { name: '增加 白色戀人' }).click();
    await next.click();
    await expect(ming).toHaveURL(/\/checkout$/);
    await expect(ming.getByText('商品 640 + 運費（選取貨方式後計算）')).toBeVisible();
    await expect(ming.getByText('商品小計')).toBeVisible();
    await shot(ming, '6-2-before-pickup', width, height);
    await ming.locator('label.option', { hasText: '宅配' }).click();
    await ming.getByLabel('地址').fill('台北市中山區松江路 1 號');
    await ming.getByLabel('收件人姓名').fill('王小明');
    await ming.getByLabel('手機').fill('0912-345-678');
    await ming.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await ming.getByLabel('ID', { exact: true }).fill('ming');
    await expect(ming.getByText('商品 640 + 運費 120（估計）')).toBeVisible();
    await expect(ming.getByText('NT$760')).toBeVisible();
    await shot(ming, '6-2-after-pickup', width, height);
    await ming.getByRole('button', { name: '確認訂單內容' }).click();
    await expect(ming.getByText('送出後請付款 NT$760 並回報')).toBeVisible();
    await ming.getByRole('button', { name: '送出訂單' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    await expect(alert('due')).toContainText('應付 NT$760');

    // C18: part of it reported; the rest is what is asked for.
    const pay = async (link: string, amount?: string) => {
      await ming.getByRole('link', { name: link, exact: true }).click();
      await ming.getByRole('button', { name: '現金' }).click();
      if (amount) await ming.getByLabel('金額（NT$）').fill(amount);
      await ming.getByRole('button', { name: '送出，等待確認' }).click();
      await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    };
    await pay('回報付款', '300');
    await expect(alert('due')).toContainText('還要付 NT$460');
    await expect(alert('due')).toContainText('已回報 NT$300，等主辦人確認');
    await shot(ming, 'C18-order-part', width, height);
    await ming.goto('/orders');
    await expect(ming.getByTestId('todo-block')).toContainText(
      '還要付 NT$460（已回報 NT$300，等主辦人確認）',
    );
    await ming.goto(`/g/${id}/order/pay`);
    await expect(ming.getByLabel('金額（NT$）')).toHaveValue('460');
    await ming.goto(`/g/${id}/order`);
    await pay('回報付款'); // the amount is filled in: the 460 left

    // C18: all of it reported; nothing asks for money any more.
    await expect(alert('reported')).toContainText('已回報 NT$760，等主辦人確認');
    await expect(alert('due')).toHaveCount(0);
    await expect(ming.getByRole('link', { name: '回報付款' })).toHaveCount(0);
    await shot(ming, 'C18-order', width, height);
    await ming.goto('/orders');
    await expect(ming.getByText('已回報 NT$760，等主辦人確認')).toBeVisible();
    await expect(ming.getByTestId('todo-block')).toHaveCount(0);
    await shot(ming, 'C18-orders', width, height);
    await ming.goto('/');
    await expect(ming.getByText('我訂了 2 件 · 已回報 NT$760，等主辦人確認')).toBeVisible();
    await expect(ming.getByText('件事要處理')).toHaveCount(0);
    await expect(ming.getByText('尚未付款')).toHaveCount(0);
    await shot(ming, 'C18-home', width, height);
    await ming.goto(`/g/${id}/order/pay`);
    await expect(ming.getByRole('heading', { name: '再回報一筆' })).toBeVisible();
    await expect(ming.getByLabel('金額（NT$）')).toHaveValue('');
    await shot(ming, 'C18-pay', width, height);

    // C19: the organizer sees it before collecting on the spot.
    const order = (await rpc(page.request, origin, `${g}ListGroupBuyOrders`, { groupBuyId: id }))
      .orders[0] as { id: string; payments: { id: string; amount: string }[] };
    await page.goto(`/manage/g/${id}/orders/${order.id}/deliver`);
    await expect(page.getByTestId('deliver-pending')).toContainText('有 2 筆 NT$760 待確認');
    await shot(page, 'C19-deliver', width, height);
    await page.getByRole('button', { name: '記一筆收款' }).click();
    await expect(page.getByTestId('pay-amount')).toHaveValue('');
    await shot(page, 'C19-record', width, height);

    // The organizer decides a report on the same page; here one is sent back.
    await page.getByRole('button', { name: '取消', exact: true }).click();
    await page.getByRole('button', { name: /^退回 .* 的 NT\$300$/ }).click();
    const back = page.getByRole('dialog');
    await back.getByRole('textbox').fill('還沒收到這筆款');
    await back.getByRole('button', { name: '退回', exact: true }).click();
    await expect(page.getByTestId('deliver-pending')).toContainText('有 1 筆 NT$460 待確認');
    await page.getByRole('button', { name: /^確認 .* 的 NT\$460$/ }).click();
    await expect(page.getByText('已確認 NT$460')).toBeVisible();
    await expect(page.getByTestId('deliver-due')).toHaveText('NT$300');
    await expect(page.getByTestId('deliver-pending')).toHaveCount(0);

    // C18: the other too, which a confirmed record allows; the order asks for the money again and says why.
    for (const p of order.payments.filter((x) => Number(x.amount) === 460)) {
      await rpc(page.request, origin, `${g}RejectPayment`, {
        paymentId: p.id,
        reason: '還沒收到這筆款',
      });
    }
    await ming.goto(`/g/${id}/order`);
    await expect(alert('due')).toContainText('應付 NT$760');
    await expect(alert('due')).toContainText('被退回：還沒收到這筆款');
    await shot(ming, 'C18-rejected', width, height);

    // 7-3: changing the order names no amount.
    await ming.goto(`/g/${id}`);
    await ming.getByRole('button', { name: '增加 白色戀人' }).click();
    await next.click();
    await ming.getByRole('button', { name: '確認訂單內容' }).click();
    await expect(ming.getByText('送出後，訂單頁會顯示還要付多少。')).toBeVisible();
    await shot(ming, '7-3-confirm', width, height);

    // 7-2: every quantity at zero is 取消訂單, and it asks first.
    await ming.goto(`/g/${id}`);
    const minus = ming.getByRole('button', { name: '減少 白色戀人' });
    await minus.click();
    await minus.click();
    await next.click();
    await ming.getByRole('button', { name: '確認訂單內容' }).click();
    await expect(ming.getByText('沒有選任何商品，這張訂單會整張取消')).toBeVisible();
    await expect(ming.getByRole('button', { name: '送出訂單' })).toHaveCount(0);
    await shot(ming, '7-2-confirm', width, height);
    await ming.getByRole('button', { name: '取消訂單' }).click();
    const dialog = ming.getByRole('dialog');
    await expect(dialog).toContainText('取消這張訂單？');
    await shot(ming, '7-2-dialog', width, height);
    const read = () => rpc(ming.request, origin, `${g}GetMyGroupBuyOrder`, { groupBuyId: id });
    expect((await read()).order.id).toBe(order.id);
    await dialog.getByRole('button', { name: '取消訂單' }).click();
    await expect(ming.getByText('已取消訂單')).toBeVisible();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}$`));
    expect((await read()).order).toBeUndefined();
    await context.close();
  });

  test(`7-2 paying for an event at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await signIn(page, `乙-${stamp}`, 'organizer');
    const e = 'EventService/';
    const start = Date.now() + 30 * DAY;
    const event = (
      await rpc(page.request, origin, `${e}CreateEvent`, {
        settings: {
          title: `桌遊聚會 ${stamp}`,
          startTime: new Date(start).toISOString(),
          endTime: new Date(start + DAY / 4).toISOString(),
          location: '台北市中山區',
          registrationDeadline: new Date(Date.now() + 20 * DAY).toISOString(),
          allowModification: true,
          payment,
        },
        items: [{ name: '入場', price: 400, allowMultiple: true }],
      })
    ).event as { id: string };
    await rpc(page.request, origin, `${e}UpdateEventStatus`, {
      id: event.id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const mia = await context.newPage();
    await mia.setViewportSize({ width, height });
    await signIn(mia, `Mia-${stamp}`, 'user');
    await mia.goto(`/e/${event.id}`);
    await mia.getByRole('button', { name: '增加 入場' }).click();
    await mia.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await mia.getByLabel('ID').fill('mia');
    await mia.getByRole('button', { name: '報名', exact: true }).click();
    const mine = mia.getByTestId('registered');
    await expect(mine).toContainText('應付 NT$400');
    const reg = (
      await rpc(mia.request, origin, `${e}GetMyEventRegistration`, { eventId: event.id })
    ).registration as { id: string };
    const report = (amount: number) =>
      rpc(mia.request, origin, `${e}AddMyRegistrationPayment`, {
        registrationId: reg.id,
        payment: cash(amount),
      });

    await report(100);
    await mia.reload();
    await expect(mine).toContainText('還要付 NT$300，已回報 NT$100，等主辦人確認');
    await report(300);
    await mia.reload();
    await expect(mia.getByTestId('pay-note')).toHaveText('已回報 NT$400，等主辦人確認');
    await shot(mia, 'C18-event', width, height);
    await mine.getByRole('link', { name: '再回報一筆' }).click();
    await expect(mia.getByLabel('金額（NT$）')).toHaveValue('');
    await expect(mia.getByText('已回報 NT$400，等主辦人確認')).toBeVisible();
    await shot(mia, 'C18-event-pay', width, height);
    await mia.goto('/orders');
    await expect(mia.getByTestId('event-cards')).toContainText('已回報 NT$400，等主辦人確認');
    await context.close();
  });
}
