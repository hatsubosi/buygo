import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// End-to-end flow 1: a member signs in with the
// dev login, chooses a spec and a quantity, agrees to the notice, fills
// pickup and contact, confirms and sends the order, then reports a payment.
// The organizer's set-up goes through the RPCs; the member's part goes only
// through the browser. Axe runs on the group-buy page, the confirm page and
// my order. Needs the API started with APP_ENV=development and
// BUYGO_DEV_LOGIN=true, and `npm start` running.

const NOTICE = '價格已含代購費與海外運費。\n先付款才會下單。';

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

/** Signs in through the dev-login block of /login. */
async function signIn(page: Page, name: string, role: '使用者' | '主辦人'): Promise<void> {
  await page.goto('/login');
  await page.getByLabel('名稱').fill(name);
  await page.getByLabel('身分').selectOption({ label: role });
  await page.getByRole('link', { name: '假登入' }).click();
  // Phones have no 個人選單 in the top bar, so wait for the dev login to send us on.
  await expect(page).not.toHaveURL(/\/login/);
}

// The member goes through it once on a phone and once on a computer .
for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`flow 1 at ${width}px: a member orders, confirms and reports a payment`, async ({
    browser,
    baseURL,
  }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const run = Date.now().toString(36);
    const orgContext = await browser.newContext({
      baseURL,
      viewport: { width: 1360, height: 900 },
    });
    const organizer = await orgContext.newPage();
    const memberContext = await browser.newContext({ baseURL, viewport: { width, height } });
    const member = await memberContext.newPage();

    // The organizer opens a group buy with a notice and two pickup options.
    await signIn(organizer, `organizer1-${run}`, '主辦人');
    const id = (
      await rpc(organizer.request, origin, 'CreateGroupBuy', {
        settings: {
          title: `流程 1 日本零食團購 ${run}`,
          deadline: new Date(Date.now() + 15 * 24 * 60 * 60 * 1000).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          noticeText: NOTICE,
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: {
            cashEnabled: true,
            transferEnabled: true,
            transferInstructions: '玉山銀行（808）\n戶名：小安\n轉帳帳號：0123-456-789',
          },
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_STORE', fee: 60, note: '7-11 或全家' },
          ],
        },
      })
    ).groupBuy.id as string;
    await rpc(organizer.request, origin, 'AddProduct', {
      groupBuyId: id,
      product: {
        name: '白色戀人 18 枚入',
        priceOriginal: '1490',
        specs: [{ name: '白巧克力' }, { name: '黑巧克力' }],
      },
    });
    await rpc(organizer.request, origin, 'UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    await orgContext.close();

    // The member signs in and opens the group buy.
    await signIn(member, `member1-${run}`, '使用者');
    await member.goto(`/g/${id}`);
    await expect(member.getByRole('heading', { name: `流程 1 日本零食團購 ${run}` })).toBeVisible();

    // Choose the second spec, twice: 2 x NT$320 = 640.
    await member.getByRole('button', { name: '增加 黑巧克力' }).click();
    await member.getByRole('button', { name: '增加 黑巧克力' }).click();
    await expect(member.getByRole('textbox', { name: '黑巧克力 數量', exact: true })).toHaveValue(
      '2',
    );
    expect(await seriousViolations(member)).toEqual([]);
    await member
      .getByRole('button', { name: '下一步：注意事項' })
      .filter({ visible: true })
      .click();

    // The notice.
    await expect(member).toHaveURL(new RegExp(`/g/${id}/notice$`));
    await member.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' }).check();
    await member.getByRole('button', { name: '同意並繼續' }).click();

    // Pickup and contact.
    await expect(member).toHaveURL(new RegExp(`/g/${id}/checkout$`));
    await member.getByRole('radio', { name: /自取/ }).check();
    await member.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await member.getByLabel('ID', { exact: true }).fill('member1');
    await member.getByRole('button', { name: '下一步：確認送出' }).click();

    // Confirm, then send.
    await expect(member).toHaveURL(new RegExp(`/g/${id}/confirm$`));
    await expect(member.getByText('訂購內容 · 2 件')).toBeVisible();
    await expect(member.getByText('送出後請付款 NT$640 並回報')).toBeVisible();
    expect(await seriousViolations(member)).toEqual([]);
    await member.getByRole('button', { name: '送出訂單' }).click();

    // My order.
    await expect(member).toHaveURL(new RegExp(`/g/${id}/order$`));
    // 回報付款 is in the message bar and under the payment records; both open the same page.
    const report = member.getByRole('link', { name: '回報付款' });
    await expect(report).toHaveCount(2);
    await expect(report.first()).toBeVisible();
    expect(await seriousViolations(member)).toEqual([]);

    // Report a transfer; the amount starts at what is due.
    await report.first().click();
    await expect(member).toHaveURL(new RegExp(`/g/${id}/order/pay$`));
    await expect(member.getByText('轉帳帳號：0123-456-789')).toBeVisible();
    await expect(member.getByLabel('金額（NT$）')).toHaveValue('640');
    await member.getByLabel('你的轉帳帳號後五碼').fill('40217');
    await member.getByRole('button', { name: '送出，等待確認' }).click();

    // Back on my order, the payment is waiting for the organizer.
    await expect(member).toHaveURL(new RegExp(`/g/${id}/order$`));
    const payment = member.getByTestId('payment');
    await expect(payment).toHaveCount(1);
    await expect(payment).toContainText('待確認');
    await expect(payment).toContainText('後五碼 40217');
    await expect(payment).toContainText('NT$640');
    expect(await seriousViolations(member)).toEqual([]);

    await memberContext.close();
  });
}
