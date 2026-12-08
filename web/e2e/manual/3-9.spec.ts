import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 3-9: the group-buy page and the product detail. An organizer (甲,
// dev login) makes three group buys through the RPCs with the canvas's
// products: an open one (15 days left), one in its last 24 hours, and one
// that 小明 ordered from and the organizer then closed. A guest chooses on the
// open one, goes to a product's detail and back, presses 下一步, signs in and
// comes back with the same quantities. Screenshots at 1360 and 390 width go
// to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

const SETTINGS = {
  sourceCurrency: 'JPY',
  exchangeRate: '0.215',
  rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
  paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
  payment: { cashEnabled: true },
  pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
};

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
      { name: '黑 L', maxQuantity: 1 },
      { name: '灰 M', maxQuantity: 3 },
      { name: '灰 L', maxQuantity: 2 },
    ],
  },
  {
    name: '無印良品 化妝水',
    description: '敏感肌系列。補充瓶不含壓頭，需要壓頭請另外備註。',
    priceOriginal: '1290',
    sourceUrl: 'https://www.muji.com/jp/ja/store/cmdty/detail/4550583',
    specs: [
      {
        name: '清爽型 400ml 大容量補充瓶',
        sourceUrl: 'https://www.muji.com/jp/ja/store/cmdty/detail/4550584',
      },
      {
        name: '高保濕型 400ml（敏感肌用・無香料・無酒精）',
        maxQuantity: 4,
        priceOriginal: '1490',
      },
      { name: '滋潤型 200ml', maxQuantity: 8, priceOriginal: '1390' },
    ],
  },
];

interface SpecJson {
  id: string;
  name?: string;
}
interface ProductJson {
  id: string;
  name: string;
  specs: SpecJson[];
}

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

/** A group buy with the canvas products, opened; returns its id and products. */
async function makeGroupBuy(page: Page, origin: string, title: string, deadline: Date) {
  const id = (
    await rpc(page.request, origin, 'CreateGroupBuy', {
      settings: { title, deadline: deadline.toISOString(), ...SETTINGS },
    })
  ).groupBuy.id as string;
  for (const product of PRODUCTS) {
    await rpc(page.request, origin, 'AddProduct', { groupBuyId: id, product });
  }
  await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
    id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });
  const products = (await rpc(page.request, origin, 'GetGroupBuy', { id }))
    .products as ProductJson[];
  return { id, products };
}

function specId(products: ProductJson[], product: string, spec: string): string {
  const p = products.find((x) => x.name === product);
  const s = p?.specs.find((x) => (x.name ?? '') === spec);
  if (!s) throw new Error(`no spec ${product} ${spec}`);
  return s.id;
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  // Let the taller viewport lay out and paint before the picture.
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/3-9-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

/** The stepper input of a spec (named after the spec, or the product for a plain one). */
function qty(page: Page, name: string) {
  return page.getByRole('textbox', { name: `${name} 數量`, exact: true });
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`3-9 group-buy page at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });

    // 甲 the organizer sets up three group buys.
    await signIn(page, `甲-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const open = await makeGroupBuy(
      page,
      origin,
      '2026 冬季東京藥妝零食代購',
      new Date(Date.now() + 15 * DAY + 60 * 60 * 1000),
    );
    const closing = await makeGroupBuy(
      page,
      origin,
      '2026 冬季東京最後加購',
      new Date(Date.now() + 5 * 60 * 60 * 1000 + 12 * 60 * 1000 + 30 * 1000),
    );
    const closed = await makeGroupBuy(
      page,
      origin,
      '2026 秋季大阪藥妝代購',
      new Date(Date.now() + 2 * DAY),
    );
    // Someone else bought the last 黑 L of the open one: 已額滿 for everyone else.
    await rpc(page.request, origin, 'SaveMyOrder', {
      groupBuyId: open.id,
      items: [{ specId: specId(open.products, 'HEATTECH 圓領長袖', '黑 L'), quantity: 1 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'kou' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });

    // 小明 orders on the third one before it closes.
    const memberContext = await browser.newContext({ baseURL });
    const member = await memberContext.newPage();
    await member.setViewportSize({ width, height });
    const memberName = `小明-${stamp}`;
    await signIn(member, memberName, 'user');
    await expect(member).toHaveURL(/\/$/);
    await rpc(member.request, origin, 'SaveMyOrder', {
      groupBuyId: closed.id,
      items: [
        { specId: specId(closed.products, '白色戀人 18 枚入', ''), quantity: 2 },
        { specId: specId(closed.products, 'HEATTECH 圓領長袖', '黑 M'), quantity: 1 },
      ],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'ming' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id: closed.id,
      status: 'LIFECYCLE_STATUS_CLOSED',
    });
    await memberContext.close();

    // A guest looks and chooses.
    const guestContext = await browser.newContext({ baseURL });
    const guest = await guestContext.newPage();
    await guest.setViewportSize({ width, height });
    await guest.goto(`/g/${open.id}`);
    await expect(guest.getByRole('heading', { name: '2026 冬季東京藥妝零食代購' })).toBeVisible();
    await expect(guest.getByText('開放中', { exact: true })).toBeVisible();
    await expect(guest.getByText('還有 15 天')).toBeVisible();
    await expect(guest.getByText(/¥1 = NT\$0\.215 · 訂時先收/)).toBeVisible();

    // A product without variants: no spec name, its stepper in the product row.
    const snack = guest.getByTestId(`product-${open.products[0].id}`);
    await expect(snack.getByTestId('specs')).toHaveCount(0);
    await expect(snack.getByText('剩 10 · 每人限購 3')).toBeVisible();
    await snack.getByRole('button', { name: '增加 白色戀人 18 枚入' }).click();
    await snack.getByRole('button', { name: '增加 白色戀人 18 枚入' }).click();
    await expect(qty(guest, '白色戀人 18 枚入')).toHaveValue('2');

    // 黑 M: one left; at it, plus stops and says why. 黑 L is 已額滿.
    await guest.getByRole('button', { name: '增加 黑 M' }).click();
    await expect(guest.getByRole('button', { name: '增加 黑 M' })).toBeDisabled();
    await expect(guest.getByText('只剩 1')).toBeVisible();
    await expect(guest.getByText('已額滿')).toBeVisible();
    await expect(guest.getByRole('button', { name: '增加 黑 L' })).toBeDisabled();

    // The product detail shares the selection.
    await guest.getByRole('link', { name: '無印良品 化妝水 的詳情' }).click();
    await expect(guest).toHaveURL(new RegExp(`/g/${open.id}/p/`));
    await expect(guest.getByRole('heading', { name: '無印良品 化妝水' })).toBeVisible();
    await expect(guest.getByRole('link', { name: /來源連結 · muji\.com/ }).first()).toHaveAttribute(
      'rel',
      'noopener noreferrer',
    );
    await guest
      .getByRole('button', { name: '增加 高保濕型 400ml（敏感肌用・無香料・無酒精）' })
      .click();
    await expect(guest.getByText('這項商品已選 1 件 · NT$320')).toBeVisible();
    await expect(guest.getByText('共 4 件 NT$1,240')).toBeVisible();
    await shot(guest, 'detail', width, height);
    await guest.getByRole('button', { name: '回到商品清單' }).click();
    await expect(guest).toHaveURL(new RegExp(`/g/${open.id}$`));
    await expect(qty(guest, '白色戀人 18 枚入')).toHaveValue('2');
    await expect(qty(guest, '黑 M')).toHaveValue('1');
    await expect(qty(guest, '高保濕型 400ml（敏感肌用・無香料・無酒精）')).toHaveValue('1');
    expect(await seriousViolations(guest)).toEqual([]);
    await shot(guest, 'open', width, height);

    // 下一步 asks the guest to sign in; back on the page the quantities are still there.
    await guest
      .getByRole('button', { name: '下一步：取貨與聯絡' })
      .filter({ visible: true })
      .click();
    await expect(guest).toHaveURL(/\/login\?redirect=/);
    await signIn(guest, `乙-${stamp}`, 'user', `/g/${open.id}`);
    await expect(guest).toHaveURL(new RegExp(`/g/${open.id}$`));
    await expect(qty(guest, '白色戀人 18 枚入')).toHaveValue('2');
    await expect(qty(guest, '黑 M')).toHaveValue('1');
    await expect(qty(guest, '高保濕型 400ml（敏感肌用・無香料・無酒精）')).toHaveValue('1');
    expect(await guest.evaluate(() => sessionStorage.getItem('buygo.cart'))).toBeNull();
    await guestContext.close();

    // The last 24 hours: amber, hours and minutes left.
    await page.goto(`/g/${closing.id}`);
    await expect(page.getByText('最後 24 小時')).toBeVisible();
    await expect(page.getByText(/剩 5 小時 1[12] 分/)).toBeVisible();
    await shot(page, 'closing', width, height);

    // Closed: every stepper off, the strip grey, and 小明 sees 查看我的訂單.
    const back = await browser.newContext({ baseURL });
    const ming = await back.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, memberName, 'user', `/g/${closed.id}`);
    await expect(ming).toHaveURL(new RegExp(`/g/${closed.id}$`));
    await expect(ming.getByText('已截止', { exact: true })).toBeVisible();
    await expect(ming.getByText('無法再下單')).toBeVisible();
    await expect(qty(ming, '白色戀人 18 枚入')).toHaveValue('2');
    for (const button of await ming.getByRole('button', { name: /^(增加|減少) / }).all()) {
      await expect(button).toBeDisabled();
    }
    await expect(ming.getByRole('link', { name: '查看我的訂單' })).toBeVisible();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'closed', width, height);
    await back.close();
  });
}
