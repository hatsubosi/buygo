import { expect, test, type APIRequestContext, type Request } from '@playwright/test';
import { devLogin } from './seed-reset';

// End-to-end flow 7: a tab left open must not act for whoever signed in
// elsewhere (frontend.md 登入狀態). Two pages share one browser context, so
// they share the session cookie, like two tabs on a home computer. Page A is
// member A on the confirm page with a filled home-delivery draft. Page B signs
// out (POST /auth/logout, what 登出 does) and signs in as member B. Page A
// comes back and 送出訂單 is clicked at once. No order of member B may carry
// member A's recipient data, and page A must have dropped A's draft.
//
// How the return is simulated: headless Chrome keeps every page visible and
// focused, so switching pages fires nothing by itself. Page A gets a window
// `blur` before page B acts (leaving), then `bringToFront()` and, in one
// script, a window `focus` (coming back) immediately followed by a click on
// 送出訂單. The write therefore starts while the GetMe of the return is still
// on its way. Makes its own group buy, so it needs no seed reset.

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

test('flow 7: a tab left open does not send an order for whoever signed in elsewhere', async ({
  browser,
  baseURL,
}) => {
  test.setTimeout(120_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = Date.now().toString(36);
  const recipient = `甲收件人${run}`;
  const address = `台北市甲路 ${run} 號`;

  // The organizer opens a group buy whose only pickup is home delivery.
  const orgContext = await browser.newContext({ baseURL });
  const organizer = await orgContext.newPage();
  await devLogin(organizer, `organizer7-${run}`, 'organizer');
  const id = (
    await rpc(organizer.request, origin, 'CreateGroupBuy', {
      settings: {
        title: `流程 7 換人 ${run}`,
        deadline: new Date(Date.now() + 15 * 24 * 60 * 60 * 1000).toISOString(),
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
        payment: { transferEnabled: true, transferInstructions: '玉山銀行（808）' },
        pickupOptions: [{ type: 'PICKUP_TYPE_HOME', fee: 100, note: '黑貓' }],
      },
    })
  ).groupBuy.id as string;
  await rpc(organizer.request, origin, 'AddProduct', {
    groupBuyId: id,
    product: { name: '白色戀人 18 枚入', priceOriginal: '1490', specs: [{ name: '白巧克力' }] },
  });
  await rpc(organizer.request, origin, 'UpdateGroupBuyStatus', {
    id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });
  await orgContext.close();

  // Page A: member A fills the order up to the confirm page.
  const context = await browser.newContext({ baseURL, viewport: { width: 1360, height: 900 } });
  const pageA = await context.newPage();
  const sentFromA: Request[] = [];
  pageA.on('request', (r) => {
    if (r.url().includes('/SaveMyOrder')) sentFromA.push(r);
  });
  await devLogin(pageA, `member7a-${run}`, 'user');
  await pageA.goto(`/g/${id}`);
  await pageA.getByRole('button', { name: '增加 白巧克力' }).click();
  await pageA
    .getByRole('button', { name: /^下一步/ })
    .filter({ visible: true })
    .click();
  await expect(pageA).toHaveURL(new RegExp(`/g/${id}/checkout$`));
  await pageA.locator('label.option', { hasText: '宅配' }).click();
  await pageA.getByLabel('地址').fill(address);
  await pageA.getByLabel('收件人姓名').fill(recipient);
  await pageA.getByLabel('手機').fill('0912345678');
  await pageA.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await pageA.getByLabel('ID', { exact: true }).fill(`line-a-${run}`);
  await pageA.getByRole('button', { name: '確認訂單內容' }).click();
  await expect(pageA).toHaveURL(new RegExp(`/g/${id}/confirm$`));
  await expect(pageA.getByText(recipient)).toBeVisible();

  // Page A is left (the window loses focus).
  await pageA.evaluate(() => window.dispatchEvent(new Event('blur')));

  // Page B, same browser: signs out, then in as member B.
  const pageB = await context.newPage();
  await pageB.goto('/');
  const out = await pageB.evaluate(async () => {
    const res = await fetch('/auth/logout', { method: 'POST', credentials: 'include' });
    return res.status;
  });
  expect(out).toBeLessThan(300);
  await devLogin(pageB, `member7b-${run}`, 'user');

  // Back to page A: focus, and 送出訂單 at once.
  await pageA.bringToFront();
  await pageA.evaluate(() => {
    window.dispatchEvent(new Event('focus'));
    const send = [...document.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('送出訂單'),
    );
    if (!send) throw new Error('no 送出訂單 button');
    send.click();
  });

  // Page A starts again as member B and says why; A's draft is gone.
  await expect(pageA.getByText('這個瀏覽器換了另一位使用者登入，頁面已重新整理')).toBeVisible();
  await expect(pageA).toHaveURL(new RegExp(`/g/${id}/checkout$`));
  await expect(pageA.getByRole('button', { name: '確認訂單內容' })).toBeVisible();
  await expect(pageA.getByText(recipient)).toHaveCount(0);
  const values = await pageA
    .locator('input, textarea')
    .evaluateAll((els) => els.map((e) => (e as HTMLInputElement).value));
  expect(values).not.toContain(recipient);
  expect(values).not.toContain(address);
  expect(sentFromA).toHaveLength(0);

  // Member B has no order carrying member A's recipient data.
  const mine = await rpc(context.request, origin, 'GetMyOrders', {
    page: { limit: 100, offset: 0 },
  });
  expect(JSON.stringify(mine)).not.toContain(recipient);
  expect(JSON.stringify(mine)).not.toContain(address);

  await context.close();
});
