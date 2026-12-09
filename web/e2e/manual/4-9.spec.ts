import {
  expect,
  test,
  type APIRequestContext,
  type Browser,
  type Page,
  type Response,
} from '@playwright/test';
import { fromBinary } from '@bufbuild/protobuf';
import {
  PreviewAdvanceRequestSchema,
  PreviewAdvanceResponseSchema,
} from '../../src/app/core/api/gen/buygo/v1/groupbuy_pb';
import { seriousViolations } from '../a11y';

// Work item 4-9: 到貨進度 and 整批推進. An organizer (dev login) opens a group
// buy with a two-spec product and a product without variants; three members
// order. The whole batch goes from 未下單 to 下單完成; then one spec is cut
// short and moved on to 海外抵達, and the preview's total must equal the
// overview's 海外抵達 total afterwards. 改成 never offers 發送完成 (IT-13).
// Screenshots at 1360 and 390 width go to e2e/screenshots/.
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

async function shot(page: Page, name: string, width: number) {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/4-9-${name}-${width}.png`, fullPage: true });
}

async function order(
  browser: Browser,
  baseURL: string | undefined,
  origin: string,
  name: string,
  groupBuyId: string,
  items: { specId: string; quantity: number }[],
) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  await rpc(page.request, origin, 'SaveMyOrder', {
    groupBuyId,
    items,
    contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
    pickup: { type: 'PICKUP_TYPE_SELF' },
  });
  await context.close();
}

/** The PreviewAdvance request the page sends (binary protobuf) with this line in it. */
const previewOf = (specId: string, quantity: number) => (r: Response) => {
  if (!r.url().endsWith('/PreviewAdvance')) return false;
  const body = r.request().postDataBuffer();
  if (!body) return false;
  const req = fromBinary(PreviewAdvanceRequestSchema, body);
  return req.lines.some((l) => l.specId === specId && l.quantity === quantity);
};

/** The overview's 合計 row as numbers: 訂購, then the seven statuses in order. */
async function totals(page: Page) {
  const cells = await page.locator('[data-testid="progress-table"] tfoot td').allTextContents();
  return cells.map((c) => Number(c.trim()));
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`4-9 progress and batch advance at ${width}px`, async ({ page, browser, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const phone = width < 768;
    await page.setViewportSize({ width, height });
    await signIn(page, `安-${stamp}`, 'organizer');
    const id = (
      await rpc(page.request, origin, 'CreateGroupBuy', {
        settings: {
          title: '2026 秋季大阪藥妝代購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      })
    ).groupBuy.id as string;
    const heat = (
      await rpc(page.request, origin, 'AddProduct', {
        groupBuyId: id,
        product: {
          name: 'HEATTECH 圓領長袖',
          priceOriginal: '1990',
          specs: [{ name: '黑 M' }, { name: '高保濕型 400ml（敏感肌用・無香料・無酒精）' }],
        },
      })
    ).product;
    const cookie = (
      await rpc(page.request, origin, 'AddProduct', {
        groupBuyId: id,
        product: { name: '白色戀人 18 枚入', priceOriginal: '1490', specs: [{ name: '' }] },
      })
    ).product;
    await rpc(page.request, origin, 'UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    const [m, long] = heat.specs.map((s: { id: string }) => s.id);
    const c = cookie.specs[0].id;
    await order(browser, baseURL, origin, `小明-${stamp}`, id, [
      { specId: m, quantity: 2 },
      { specId: c, quantity: 1 },
    ]);
    await order(browser, baseURL, origin, `阿華-${stamp}`, id, [
      { specId: m, quantity: 3 },
      { specId: long, quantity: 1 },
    ]);
    await order(browser, baseURL, origin, `小芸-${stamp}`, id, [{ specId: c, quantity: 2 }]);

    await page.goto(`/manage/g/${id}/progress`);
    await expect(page.getByRole('heading', { level: 2, name: '到貨進度' })).toBeVisible();
    await expect(page.locator('.card').nth(0)).toContainText('3 人');
    await expect(page.locator('.card').nth(1)).toContainText('9 件');
    await shot(page, 'overview-start', width);

    // 1. The whole batch: 未下單 → 下單完成, everything ticked and full.
    await page.getByTestId('batch-link').click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress/batch$`));
    const from = page.getByTestId('batch-from');
    const to = page.getByTestId('batch-to');
    await expect(from.locator('option:checked')).toHaveText(/未下單（9 件）/);
    await expect(to.locator('option')).toHaveText([
      '下單完成',
      '海外抵達',
      '海外發送',
      '國內抵達',
      '失敗',
    ]);
    await expect(page.locator('tbody[data-spec]')).toHaveCount(3);
    await expect(page.getByTestId('batch-confirm')).toHaveText('確認：9 件改為下單完成');
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'batch-all', width);
    await page.getByTestId('batch-confirm').click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    if (!phone) {
      await expect.poll(() => totals(page)).toEqual([9, 0, 9, 0, 0, 0, 0, 0]);
    } else {
      await expect(page.locator('.spec-card ui-tag', { hasText: '下單完成' })).toHaveText([
        '下單完成 5',
        '下單完成 1',
        '下單完成 3',
      ]);
    }

    // 2. 下單完成 → 海外抵達 with 黑 M cut from 5 to 3.
    await page.getByTestId('batch-link').click();
    await expect(from.locator('option:checked')).toHaveText(/下單完成（9 件）/);
    await expect(to.locator('option:checked')).toHaveText('海外抵達');
    // 發送完成 is marked per person on the shipping page, never here.
    await expect(to.locator('option', { hasText: '發送完成' })).toHaveCount(0);
    const qty = page.locator(`tbody[data-spec="${m}"] input.qty`);
    await expect(qty).toHaveValue('5');
    const previewed = page.waitForResponse(previewOf(m, 3));
    await qty.fill('3');
    const preview = fromBinary(PreviewAdvanceResponseSchema, await (await previewed).body());
    const previewTotal = preview.allocations.reduce((sum, a) => sum + a.quantity, 0);
    expect(previewTotal).toBe(3 + 1 + 3);
    const row = page.locator(`tbody[data-spec="${m}"]`);
    await expect(row).toHaveClass(/is-changed/);
    await expect(row.locator('app-allocation-list li')).toHaveCount(2);
    await expect(row.locator('app-allocation-list')).toContainText(`小明-${stamp}`);
    await expect(row.locator('app-allocation-list')).toContainText('這次只到 1 件');
    await expect(page.getByTestId('sum-moved')).toHaveText(`${previewTotal} 件`);
    await expect(page.locator('aside')).toContainText('留下2 件');
    await shot(page, 'batch-short', width);
    await page.getByTestId('batch-confirm').click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));

    if (!phone) {
      // The overview's 海外抵達 total is what the preview listed.
      await expect.poll(async () => (await totals(page))[3]).toBe(previewTotal);
      expect(await totals(page)).toEqual([9, 0, 2, previewTotal, 0, 0, 0, 0]);
      // The single-spec panel beside the table.
      await page.locator('.row-btn', { hasText: '黑 M' }).click();
      const panel = page.locator('aside app-spec-panel');
      await expect(panel.locator('h3')).toHaveText('HEATTECH 圓領長袖・黑 M');
      await expect(
        panel.getByTestId('panel-to').locator('option', { hasText: '發送完成' }),
      ).toHaveCount(0);
      await expect(panel.locator('app-allocation-list li')).toHaveCount(2);
      expect(await seriousViolations(page)).toEqual([]);
      await shot(page, 'overview-panel', width);
    } else {
      const card = page.locator('.spec-card', { hasText: '黑 M' });
      await expect(card.locator('ui-tag')).toHaveText(['下單完成 2', '海外抵達 3']);
      expect(await seriousViolations(page)).toEqual([]);
      await shot(page, 'overview-cards', width);
      // A tap opens the panel as a bottom sheet.
      await card.click();
      const sheet = page.getByRole('dialog');
      await expect(sheet).toContainText('HEATTECH 圓領長袖・黑 M');
      await expect(
        sheet.getByTestId('panel-to').locator('option', { hasText: '發送完成' }),
      ).toHaveCount(0);
      await expect(sheet.locator('app-allocation-list li')).not.toHaveCount(0);
      await shot(page, 'sheet', width);
    }
  });
}
