import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 2-12: the products page. An organizer (dev login) makes a group buy
// through the RPC, then on /manage/g/:id/products adds a product without specs
// (數量上限 3), a product with five specs, changes the first one's price (its
// default spec keeps its ID, A-1e) and removes a spec nobody ordered. Screenshots
// at 1360 and 390 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

interface SpecJson {
  id: string;
  name?: string;
  isDefault?: boolean;
  maxQuantity?: number;
}
interface ProductJson {
  id: string;
  name: string;
  priceOriginal: string;
  specs: SpecJson[];
}

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function products(page: Page, origin: string, id: string): Promise<ProductJson[]> {
  return ((await rpc(page.request, origin, 'GroupBuyService/GetGroupBuy', { id })).products ??
    []) as ProductJson[];
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  await page.screenshot({ path: `e2e/screenshots/2-12-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

const SIZES = ['XS', 'S', 'M', 'L', 'XL'];

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`2-12 products at ${width}px`, async ({ page, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    await page.setViewportSize({ width, height });
    const query = new URLSearchParams({
      name: `甲-${width}-${Date.now()}`,
      role: 'organizer',
      redirect: '/',
    });
    await page.goto(`/auth/dev/login?${query.toString()}`);
    await expect(page).toHaveURL(/\/$/);
    const id = (
      await rpc(page.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title: '2026 冬季東京藥妝零食代購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      })
    ).groupBuy.id as string;

    await page.goto(`/manage/g/${id}/products`);
    await expect(page.getByRole('heading', { name: '商品 0 項' })).toBeVisible();
    await expect(page.getByText('還沒有商品')).toBeVisible();
    await expect(page.getByRole('link', { name: '產生存取權杖' })).toHaveAttribute(
      'href',
      '/me/tokens',
    );
    // The API docs the site serves for agents (docs/api/, copied by angular.json).
    const docsLink = page.getByRole('link', { name: '看 API 文件' });
    await expect(docsLink).toHaveAttribute('href', '/docs/api/README.md');
    const docs = await page.request.get('/docs/api/README.md');
    expect(docs.ok()).toBe(true);
    expect(await docs.text()).toContain('BatchAddProducts');
    expect((await page.request.get('/docs/api/api.md')).ok()).toBe(true);

    // 1. A product without specs, 數量上限 3: no spec name or list anywhere.
    await page.getByRole('button', { name: '新增商品' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('heading', { name: '新增商品' })).toBeVisible();
    await dialog.getByLabel('商品名稱').fill('白色戀人 18 枚入');
    await dialog.getByLabel('原始價格（JPY）').fill('1490');
    await dialog.getByLabel('來源連結 （選填）', { exact: true }).fill('https://www.ishiya.co.jp/');
    await dialog.getByRole('spinbutton', { name: /^數量上限/ }).fill('3');
    await expect(dialog.getByLabel('規格名稱')).toHaveCount(0);
    if (width < 768) await shot(page, 'editor', width, height);
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('已儲存')).toBeVisible();
    await expect(page.getByRole('heading', { name: '商品 1 項' })).toBeVisible();
    await expect(page.getByTestId('spec-row')).toHaveCount(0);
    const plainRow = page.getByTestId('product-row').first();
    await expect(plainRow).toContainText('白色戀人 18 枚入');
    await expect(plainRow).toContainText('¥1,490');
    await expect(plainRow).toContainText('NT$320');
    await expect(plainRow).toContainText('ishiya.co.jp');

    let list = await products(page, origin, id);
    expect(list).toHaveLength(1);
    expect(list[0].specs).toHaveLength(1);
    expect(list[0].specs[0].name ?? '').toBe('');
    expect(list[0].specs[0].isDefault).toBe(true);
    expect(list[0].specs[0].maxQuantity).toBe(3);
    const defaultSpecId = list[0].specs[0].id;

    // 2. A product with five specs.
    await page.getByRole('button', { name: '新增商品' }).click();
    await dialog.getByLabel('商品名稱').fill('HEATTECH 圓領長袖');
    await dialog.getByLabel('原始價格（JPY）').fill('1290');
    await dialog.getByRole('button', { name: '加規格' }).click();
    for (let i = 2; i < SIZES.length; i++) {
      await dialog.getByRole('button', { name: '加規格' }).click();
    }
    const names = dialog.getByLabel('規格名稱');
    await expect(names).toHaveCount(5);
    for (const [i, size] of SIZES.entries()) await names.nth(i).fill(`黑 ${size}`);
    await dialog
      .getByRole('spinbutton', { name: /^數量上限/ })
      .nth(1)
      .fill('5');
    if (width >= 768) await shot(page, 'editor', width, height);
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByRole('heading', { name: '商品 2 項' })).toBeVisible();
    await expect(page.getByTestId('spec-row')).toHaveCount(5);
    await expect(page.getByTestId('product-row').nth(1)).toContainText(
      'HEATTECH 圓領長袖（5 種規格）',
    );
    list = await products(page, origin, id);
    expect(list[1].specs.map((s) => s.name)).toEqual(SIZES.map((s) => `黑 ${s}`));
    expect(list[1].specs.every((s) => !s.isDefault)).toBe(true);

    // 3. Change the price of the product without specs: its default spec keeps its ID.
    await page.getByRole('button', { name: '編輯：白色戀人 18 枚入' }).click();
    await expect(dialog.getByRole('heading', { name: '編輯商品' })).toBeVisible();
    await expect(dialog.getByRole('spinbutton', { name: /^數量上限/ })).toHaveValue('3');
    await dialog.getByLabel('原始價格（JPY）').fill('1590');
    await dialog.getByRole('button', { name: '儲存' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId('product-row').first()).toContainText('¥1,590');
    list = await products(page, origin, id);
    expect(list[0].priceOriginal).toBe('1590');
    expect(list[0].specs.map((s) => s.id)).toEqual([defaultSpecId]);
    expect(list[0].specs[0].name ?? '').toBe('');
    expect(list[0].specs[0].maxQuantity).toBe(3);

    // 4. Remove a spec nobody ordered (編輯 on a spec line opens its product).
    const kept = list[1].specs.filter((s) => s.name !== '黑 XL').map((s) => s.id);
    await page.getByRole('button', { name: '編輯：黑 XL' }).click();
    await dialog.getByRole('button', { name: '移除規格：黑 XL' }).click();
    await expect(dialog.getByLabel('規格名稱')).toHaveCount(4);
    await dialog.getByRole('button', { name: '儲存' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId('spec-row')).toHaveCount(4);
    await expect(page.getByTestId('product-row').nth(1)).toContainText('（4 種規格）');
    list = await products(page, origin, id);
    expect(list[1].specs.map((s) => s.id)).toEqual(kept);

    await shot(page, 'products', width, height);
    expect(await seriousViolations(page)).toEqual([]);
  });
}
