import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 3-10: notice, pickup and contact, confirm. An organizer (甲, dev
// login) opens a group buy with a notice and three pickup options, each with
// a note. 小明 chooses four items on /g/:id, agrees to the notice (下一步 is
// off until he ticks it), picks 店到店, is stopped by the empty required
// fields, fills them, confirms and sends. He lands on /g/:id/order, and the
// order the server keeps has payable = goods + shipping. Screenshots at 1360
// and 390 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

const NOTICE = [
  '價格已含代購費與海外運費。若關稅超出預期，會依商品金額比例向大家分攤並另行通知。',
  '先付款才會下單。截止後三天內未付款視為取消。',
  '官方缺貨時依下單時間先後分配，沒分到的會退款。',
].join('\n');

const PRODUCTS = [
  {
    name: '白色戀人 18 枚入',
    priceOriginal: '1490',
    specs: [{ name: '', maxQuantity: 10, perPersonLimit: 3 }],
  },
  {
    name: 'HEATTECH 圓領長袖',
    priceOriginal: '1290',
    specs: [
      { name: '黑 S', maxQuantity: 2 },
      { name: '黑 M', maxQuantity: 1 },
    ],
  },
  {
    name: '無印良品 化妝水',
    priceOriginal: '1290',
    specs: [
      { name: '清爽型 400ml 大容量補充瓶' },
      { name: '高保濕型 400ml（敏感肌用・無香料・無酒精）', maxQuantity: 4, priceOriginal: '1490' },
    ],
  },
];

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
  await page.screenshot({ path: `e2e/screenshots/3-10-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`3-10 ordering at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });

    await signIn(page, `甲-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const id = (
      await rpc(page.request, origin, 'CreateGroupBuy', {
        settings: {
          title: '2026 冬季東京藥妝零食代購',
          deadline: new Date(Date.now() + 15 * DAY).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          noticeText: NOTICE,
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: { cashEnabled: true },
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_STORE', fee: 60, note: '7-11 或全家' },
            { type: 'PICKUP_TYPE_HOME', fee: 120 },
          ],
        },
      })
    ).groupBuy.id as string;
    for (const product of PRODUCTS) {
      await rpc(page.request, origin, 'AddProduct', { groupBuyId: id, product });
    }
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', `/g/${id}`);
    await expect(ming).toHaveURL(new RegExp(`/g/${id}$`));

    // Choose 4 items: 640 + 280 + 320 = 1,240.
    await ming.getByRole('button', { name: '增加 白色戀人 18 枚入' }).click();
    await ming.getByRole('button', { name: '增加 白色戀人 18 枚入' }).click();
    await ming.getByRole('button', { name: '增加 黑 M' }).click();
    await ming
      .getByRole('button', { name: '增加 高保濕型 400ml（敏感肌用・無香料・無酒精）' })
      .click();
    await ming
      .getByRole('button', { name: '下一步：取貨與聯絡' })
      .filter({ visible: true })
      .click();

    // The notice: 下一步 stays off until it is agreed.
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/notice$`));
    await expect(ming.getByText('官方缺貨時依下單時間先後分配')).toBeVisible();
    const agreeNext = ming.getByRole('button', { name: '同意並繼續' });
    await expect(agreeNext).toBeDisabled();
    await ming.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' }).check();
    await expect(agreeNext).toBeEnabled();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'notice', width, height);
    await agreeNext.click();

    // Pickup and contact: each option shows the organizer's note.
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/checkout$`));
    const self = ming.locator('label.option', { hasText: '自取' });
    await expect(self).toContainText('面交（限雙北）');
    await expect(self).toContainText('免運');
    const store = ming.locator('label.option', { hasText: '店到店' });
    await expect(store).toContainText('7-11 或全家');
    await expect(store).toContainText('+NT$60');
    await store.click();

    // Required fields left empty: not sent, errors under the fields.
    await ming.getByRole('button', { name: '確認訂單內容' }).click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/checkout$`));
    await expect(ming.getByText('請填寫超商')).toBeVisible();
    await expect(ming.getByText('請填寫門市名稱')).toBeVisible();
    await expect(ming.getByText('請填寫收件人姓名')).toBeVisible();
    await expect(ming.getByText('請選擇聯絡方式')).toBeVisible();
    await expect(ming.getByLabel('超商')).toBeFocused();
    await expect(ming.getByLabel('門市名稱')).toHaveAttribute('aria-invalid', 'true');
    await shot(ming, 'checkout-errors', width, height);

    await ming.getByLabel('超商').selectOption('7-ELEVEN');
    await ming.getByLabel('門市名稱').fill('松江門市');
    await ming.getByLabel('收件人姓名（要和證件相同）').fill('王小明');
    await ming.getByLabel('手機').fill('0912-345-678');
    await ming.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await ming.getByLabel('ID', { exact: true }).fill('xiaoming');
    await ming.getByRole('textbox', { name: /^備註/ }).fill('白色戀人如果缺貨可以換成 12 枚入');
    await expect(ming.getByText('商品 1,240 + 運費 60（估計）')).toBeVisible();
    await expect(ming.getByText('請填寫門市名稱')).toHaveCount(0);
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'checkout', width, height);
    await ming.getByRole('button', { name: '確認訂單內容' }).click();

    // Confirm: what was chosen, the option's note, the estimate, the payment timing.
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/confirm$`));
    await expect(ming.getByText('訂購內容 · 4 件')).toBeVisible();
    await expect(ming.getByText('店到店 · 7-ELEVEN 松江門市')).toBeVisible();
    await expect(ming.getByText('（7-11 或全家）')).toBeVisible();
    await expect(ming.getByText('王小明 · 0912-345-678')).toBeVisible();
    await expect(ming.getByText('LINE · xiaoming')).toBeVisible();
    await expect(ming.getByText('NT$1,300', { exact: true })).toBeVisible();
    await expect(ming.getByText('訂時先收')).toBeVisible();
    await expect(ming.getByText('送出後請付款 NT$1,300 並回報')).toBeVisible();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'confirm', width, height);
    await ming.getByRole('button', { name: '送出訂單' }).click();

    // Sent: on the order page, and the server's payable is goods plus shipping.
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/order$`));
    const order = (await rpc(ming.request, origin, 'GetMyGroupBuyOrder', { groupBuyId: id })).order;
    expect(order.goodsAmount).toBe('1240');
    expect(order.shippingFee).toBe('60');
    expect(order.summary.payable).toBe(
      String(Number(order.goodsAmount) + Number(order.shippingFee)),
    );
    expect(order.summary.payable).toBe('1300');
    expect(order.noticeAgreedAt).toBeTruthy();
    expect(order.pickup).toMatchObject({
      type: 'PICKUP_TYPE_STORE',
      storeBrand: '7-ELEVEN',
      storeName: '松江門市',
      recipientName: '王小明',
    });
    expect(order.contact).toMatchObject({ platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' });

    // Back on the list the selection starts from the saved order, and the
    // notice is not asked for again.
    await ming.goto(`/g/${id}`);
    await expect(ming.getByRole('textbox', { name: '白色戀人 18 枚入 數量' })).toHaveValue('2');
    await ming.getByRole('button', { name: '增加 黑 S' }).click();
    await ming
      .getByRole('button', { name: '下一步：取貨與聯絡' })
      .filter({ visible: true })
      .click();
    await expect(ming).toHaveURL(new RegExp(`/g/${id}/checkout$`));
    await expect(ming.getByLabel('門市名稱')).toHaveValue('松江門市');
    await context.close();
  });
}
