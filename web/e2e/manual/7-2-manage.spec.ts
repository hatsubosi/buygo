import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2, part 5 (docs/ux-review.md H2, H3, H6, H8, H9, H13 and the
// 17-x to 37-x items marked 第五批): what organizers and sysadmins see. Short
// rows on phones, the allocation that does not flicker, the page that says a
// delivery is done, one primary button per page, lists that line up.
// Screenshots at 390 and 1360 go to e2e/screenshots/7-2/. Needs the dev
// login; makes its own data.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function shot(page: Page, name: string, width: number) {
  expect(await seriousViolations(page)).toEqual([]);
  const wide = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(wide, `${name} scrolls sideways`).toBeLessThanOrEqual(0);
  await page.screenshot({ path: `e2e/screenshots/7-2/${name}-${width}.png` });
}

const boxOf = (target: Locator) =>
  target.first().evaluate((el) => {
    const { left, right, top, bottom, width, height } = el.getBoundingClientRect();
    return { left, right, top, bottom, width, height, middle: (top + bottom) / 2 };
  });
const css = (target: Locator, property: string) =>
  target.first().evaluate((el, p) => getComputedStyle(el).getPropertyValue(p), property);
const primaries = (page: Page) =>
  page
    .locator('main .ui-btn--primary:visible')
    .evaluateAll((els) => els.map((el) => el.textContent?.replace(/\s+/g, ' ').trim()));

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  const phone = width < 768;

  test(`7-2 the management pages at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(300_000);
    page.setDefaultTimeout(10_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await page.goto(`/auth/dev/login?name=an-${stamp}&role=sysadmin&redirect=/`);
    await expect(page).toHaveURL(/\/$/);

    const G = 'GroupBuyService/';
    const E = 'EventService/';
    const call = (path: string, body: unknown) => rpc(page.request, origin, path, body);
    const g = (
      await call(`${G}CreateGroupBuy`, {
        settings: {
          title: `大阪藥妝 ${stamp}`,
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' }],
        },
      })
    ).groupBuy.id as string;
    const addProduct = async (name: string, spec: string) =>
      (
        await call(`${G}AddProduct`, {
          groupBuyId: g,
          product: { name, priceOriginal: '1600', specs: [{ name: spec, maxQuantity: 40 }] },
        })
      ).product.specs[0].id as string;
    const cookie = await addProduct('白色戀人 18 枚入', '');
    const shirt = await addProduct('HEATTECH 圓領長袖', '黑 M');
    await call(`${G}UpdateGroupBuyStatus`, { id: g, status: 'LIFECYCLE_STATUS_OPEN' });
    const { event } = await call(`${E}CreateEvent`, {
      settings: {
        title: `桌遊聚會 ${stamp}`,
        startTime: new Date(Date.now() + 30 * DAY).toISOString(),
        endTime: new Date(Date.now() + 30 * DAY + DAY / 6).toISOString(),
        location: '骰子工坊',
        payment: { cashEnabled: true },
      },
      items: [
        { name: '入場', price: 300, allowMultiple: true },
        { name: '午餐便當', price: 150 },
      ],
    });
    await call(`${E}UpdateEventStatus`, { id: event.id, status: 'LIFECYCLE_STATUS_OPEN' });
    const { items } = await call(`${E}GetEvent`, { id: event.id });

    for (const who of ['mia', 'kai', 'lin']) {
      const context = await browser.newContext({ baseURL });
      const member = await context.newPage();
      await member.goto(`/auth/dev/login?name=${who}-${stamp}&role=user&redirect=/`);
      const contact = { platform: 'CONTACT_PLATFORM_LINE', handle: who };
      await rpc(member.request, origin, `${G}SaveMyOrder`, {
        groupBuyId: g,
        items: [
          { specId: cookie, quantity: 2 },
          ...(who === 'mia' ? [{ specId: shirt, quantity: 1 }] : []),
        ],
        contact,
        pickup: { type: 'PICKUP_TYPE_SELF' },
      });
      if (who === 'mia') {
        await rpc(member.request, origin, `${E}SaveMyRegistration`, {
          eventId: event.id,
          items: [{ eventItemId: items[0].id, quantity: 1 }],
          contact,
        });
      }
      await context.close();
    }
    const advance = (from: string, to: string, lines: { specId: string; quantity: number }[]) =>
      call(`${G}AdvanceStatus`, {
        groupBuyId: g,
        fromStatus: `ORDER_ITEM_STATUS_${from}`,
        toStatus: `ORDER_ITEM_STATUS_${to}`,
        lines,
      });
    const cookies = { specId: cookie, quantity: 6 };
    await advance('UNORDERED', 'ORDERED', [cookies, { specId: shirt, quantity: 1 }]);
    await advance('ORDERED', 'ARRIVED_OVERSEAS', [cookies]);
    await advance('ARRIVED_OVERSEAS', 'SHIPPED_OVERSEAS', [cookies]);

    await test.step('H2, H6, 22-1 a batch: the allocation stays until the new one comes', async () => {
      await page.goto(`/manage/g/${g}/progress/batch`);
      const row = page.locator(`tbody[data-spec="${cookie}"]`);
      const quantity = row.getByRole('spinbutton');
      await expect(quantity).toHaveValue('6');
      await expect(page.getByTestId('sum-people')).toHaveText('3 人');
      await expect(page.getByText('推進後不能退回')).toBeVisible();
      if (phone) {
        const all = page.getByRole('checkbox', { name: '全選' });
        const one = row.getByRole('checkbox');
        expect(Math.abs((await boxOf(all)).left - (await boxOf(one)).left)).toBeLessThanOrEqual(1);
        const label = await boxOf(page.locator('.tick__all'));
        expect(Math.abs((await boxOf(all)).middle - label.middle)).toBeLessThanOrEqual(1);
      }
      await quantity.fill('3');
      const list = row.locator('app-allocation-list');
      await expect(list).toContainText(`mia-${stamp}`);
      await expect(list).not.toContainText('重新計算中');
      await expect(page.getByTestId('sum-people')).toHaveText('2 人');
      const before = await boxOf(list);

      // Hold the next answer back and look at the page while it waits.
      let release: () => void = () => undefined;
      const held = new Promise<void>((done) => (release = done));
      await page.route('**/api/buygo.v1.*/PreviewAdvance', async (route) => {
        await held;
        await route.continue();
      });
      await quantity.fill('');
      await expect(list).toContainText('還沒填數量');
      expect(await quantity.inputValue()).toBe('');
      expect((await boxOf(list)).height).toBe(before.height);
      await expect(page.getByTestId('sum-people')).toHaveText('2 人');
      await quantity.fill('4');
      await expect(list).toContainText('重新計算中');
      expect((await boxOf(list)).height).toBe(before.height);
      await expect(page.getByTestId('sum-people')).toHaveText('2 人');
      await shot(page, 'H2-batch-waiting', width);
      release();
      await expect(list).not.toContainText('重新計算中');
      await page.unroute('**/api/buygo.v1.*/PreviewAdvance');
    });
    await advance('SHIPPED_OVERSEAS', 'ARRIVED_DOMESTIC', [cookies]);

    await test.step('23-1, 23-2, H8, H9 the orders: short rows on a phone', async () => {
      await page.goto(`/manage/g/${g}/orders`);
      const row = page.locator('tbody tr', { hasText: `mia-${stamp}` });
      await expect(row.getByRole('link', { name: '出貨' })).toBeVisible();
      const opener = row.getByRole('button', { name: `mia-${stamp}的其他資料` });
      if (!phone) {
        await expect(opener).toBeHidden();
        await expect(row.getByRole('link', { name: '調整訂單' })).toBeVisible();
        await shot(page, '23-2-orders', width);
        return;
      }
      const search = await boxOf(page.locator('.ui-search'));
      expect(search.width).toBeGreaterThan(width - 40);
      const chips = await page.locator('.chip').evaluateAll((els) => els.map((e) => e.offsetTop));
      expect(new Set(chips).size).toBe(1);
      expect((await boxOf(row)).height).toBeLessThanOrEqual(84);
      await expect(row.getByText('LINE・mia')).toBeHidden();
      await expect(row.getByRole('link', { name: '調整訂單' })).toBeHidden();
      await shot(page, '23-2-orders', width);
      // Anywhere on the row but 出貨 opens it.
      await row.locator('.name').click({ force: true }); // what covers the row takes it
      await expect(opener).toHaveAttribute('aria-expanded', 'true');
      await expect(row.getByText('LINE・mia')).toBeVisible();
      await expect(row.getByText('面交（限雙北）')).toBeVisible();
      const adjust = await boxOf(row.getByRole('link', { name: '調整訂單' }));
      expect((await boxOf(row)).right - adjust.right).toBeLessThanOrEqual(14);
      await shot(page, '23-2-orders-open', width);
      await opener.press('Enter');
      await expect(opener).toHaveAttribute('aria-expanded', 'false');
    });

    await test.step('25-1, 25-2, 25-3 adjusting an order: one primary button', async () => {
      const row = page.locator('tbody tr', { hasText: `mia-${stamp}` });
      if (phone) await row.locator('.name').click({ force: true }); // what covers the row takes it
      await row.getByRole('link', { name: '調整訂單' }).click();
      await expect(page.getByTestId('order-title')).toBeVisible();
      expect(await primaries(page)).toEqual(['儲存']);
      const fail = page.getByRole('button', { name: '標為失敗' }).first();
      await expect(fail).toHaveClass(/ui-btn--danger/);
      expect(await css(page.getByTestId('payable'), 'font-size')).toBe('20px');
      await page.getByTestId('payable').scrollIntoViewIfNeeded();
      await shot(page, '25-adjust', width);
    });

    await test.step('26-1, 26-2, H3, H9 delivering: 海外交付 on request, then it says so', async () => {
      await page.goto(`/manage/g/${g}/orders`);
      await page
        .locator('tbody tr', { hasText: `mia-${stamp}` })
        .getByRole('link', { name: '出貨' })
        .click();
      await expect(page.getByTestId('deliver-submit')).toHaveText('標記這 2 件為發送完成');
      expect(await primaries(page)).toEqual(['標記這 2 件為發送完成']);
      await expect(page.getByText('標記後不能退回')).toBeVisible();
      const overseas = page.locator('[data-item]', { hasText: 'HEATTECH' });
      const domestic = page.locator('[data-item]', { hasText: '白色戀人' });
      for (const item of [overseas, domestic]) {
        const card = await boxOf(item);
        const tick = await boxOf(item.getByRole('checkbox'));
        expect(card.right - tick.right).toBeLessThanOrEqual(14);
        const price = await boxOf(item.locator('.item__price'));
        const name = await boxOf(item.locator('.item__name'));
        expect(price.top).toBeLessThan(name.bottom);
      }
      await expect(overseas.getByRole('checkbox')).toBeDisabled();
      await shot(page, 'H3-deliver', width);
      await page.getByRole('button', { name: '他在海外直接拿貨？' }).click();
      await expect(overseas.getByRole('checkbox')).toBeEnabled();
      await page.getByRole('button', { name: '取消海外交付' }).click();
      await expect(overseas.getByRole('checkbox')).toBeDisabled();
      await page.getByTestId('deliver-submit').click();
      const done = page.getByTestId('deliver-done');
      await expect(done.getByRole('heading')).toHaveText(`已出貨給mia-${stamp}`);
      await expect(done.getByRole('link', { name: '回訂單列表' })).toBeVisible();
      await shot(page, 'H3-done', width);
      await done.getByRole('link', { name: `下一位：kai-${stamp}（2 件）` }).click();
      await expect(page.getByTestId('deliver-title')).toHaveText(`交給kai-${stamp}`);

      // lin ordered last: what comes next is kai, who was passed over.
      await page.goto(`/manage/g/${g}/orders`);
      await page
        .locator('tbody tr', { hasText: `lin-${stamp}` })
        .getByRole('link', { name: '出貨' })
        .click();
      await expect(page.getByTestId('deliver-next')).toContainText(`下一位：kai-${stamp}（2 件`);
      await page.getByTestId('deliver-submit').click();
      await done.getByRole('link', { name: `下一位：kai-${stamp}（2 件）` }).click();
      await page.getByTestId('deliver-submit').click();
      await expect(done.getByRole('heading')).toHaveText(`已出貨給kai-${stamp}`);
      await expect(done).toContainText('沒有其他有貨可出的人');
    });

    await test.step('24-2, 24-3 ordering for somebody: a narrow card', async () => {
      await page.goto(`/manage/g/${g}/orders/new`);
      const card = page.locator('.lookup');
      expect((await boxOf(card)).width).toBeLessThanOrEqual(640);
      const text = await boxOf(card.locator('p'));
      expect((await boxOf(card.locator('form'))).top - text.bottom).toBeGreaterThanOrEqual(12);
      await shot(page, '24-lookup', width);
    });

    await test.step('28-2, 28-3, 28-4 costs: save the rate before re-pricing', async () => {
      await page.goto(`/manage/g/${g}/costs`);
      const reprice = page.getByRole('button', { name: '以目前匯率重新計價所有訂單' });
      await expect(reprice).toBeEnabled();
      expect(await primaries(page)).toEqual([]);
      await page.getByTestId('pricing-rate').fill('0.21');
      await expect(reprice).toBeDisabled();
      await expect(page.getByTestId('save-first')).toHaveText('先儲存匯率再重新計價');
      await reprice.scrollIntoViewIfNeeded();
      await shot(page, '28-2-costs', width);
      await page.getByTestId('pricing-rate').fill('0.2');
      await reprice.click();
      const dialog = page.getByRole('dialog');
      const small = await boxOf(dialog.locator('.ui-dialog__eyebrow'));
      expect(small.bottom).toBeLessThanOrEqual((await boxOf(dialog.getByRole('heading'))).top + 1);
      await shot(page, '28-4-reprice', width);
      await dialog.getByRole('button', { name: '關閉' }).click();
    });

    await test.step('20-1, 20-2, 20-3 the products table', async () => {
      await page.goto(`/manage/g/${g}/products`);
      const edit = page.getByRole('button', { name: /^編輯：/ }).first();
      await expect(edit).toHaveClass(/ui-btn--secondary/);
      if (!phone) {
        expect(await css(page.locator('td[data-label="訂購"]'), 'text-align')).toBe('right');
        expect(await css(page.locator('.table-wrap'), 'border-top-width')).toBe('1px');
      }
      await shot(page, '20-products', width);
    });

    await test.step('17-2, 18-1, 18-2, 29-1, 29-2 one title and a way back', async () => {
      await page.goto('/manage');
      const title = page.getByRole('heading', { level: 1 });
      if (!phone) {
        const button = await boxOf(page.getByRole('link', { name: '開新團購' }));
        expect(Math.abs((await boxOf(title)).middle - button.middle)).toBeLessThanOrEqual(1);
      }
      await shot(page, '17-2-home', width);
      for (const [path, name, gone] of [
        ['/manage/g/new', '開新團購', '團購設定'],
        ['/manage/e/new', '開新活動', '活動設定'],
      ]) {
        await page.goto(path);
        await expect(title).toHaveText(name);
        await expect(page.getByRole('heading', { name: gone })).toHaveCount(0);
        await expect(page.locator('a.back svg')).toBeVisible();
        await expect(page.getByText('封面圖（選填）')).toBeVisible();
        await shot(page, path === '/manage/g/new' ? '18-new' : '29-new', width);
      }
    });

    await test.step('30-1, 32-1, 32-2 the event: registrations and settings', async () => {
      await page.goto(`/manage/e/${event.id}/registrations`);
      await expect(page.locator('.total__name').first()).toBeVisible();
      expect(await css(page.locator('.total__name'), 'font-weight')).toBe('400');
      await shot(page, '30-registrations', width);
      await page.goto(`/manage/e/${event.id}/settings`);
      const row = page.getByTestId('item-row').first();
      await expect(row).toContainText('已有人報名，不能刪除');
      if (!phone) {
        const name = await boxOf(row.locator('td[data-label="名稱"] input'));
        const tick = await boxOf(row.locator('.tick input'));
        expect(Math.abs(name.middle - tick.middle)).toBeLessThanOrEqual(2);
        const hint = await boxOf(row.getByText('已有人報名，不能刪除'));
        expect(hint.height).toBeLessThan(26);
      }
      await expect(page.getByText('只能封存。封存後')).toBeVisible();
      await row.scrollIntoViewIfNeeded();
      await shot(page, '32-settings', width);
    });

    await test.step('33-1, H13 the users: short rows and a sheet on a phone', async () => {
      await page.goto('/admin/users');
      await page.getByRole('searchbox').fill(stamp);
      await expect(page.getByTestId(/^user-/)).toHaveCount(4);
      const row = page.getByTestId(`user-kai-${stamp}`);
      const opener = row.getByRole('button', { name: `管理kai-${stamp}` });
      if (!phone) {
        await expect(opener).toBeHidden();
        await expect(row.getByRole('combobox')).toBeVisible();
        await shot(page, '33-users', width);
        return;
      }
      expect((await boxOf(row)).height).toBeLessThanOrEqual(72);
      await expect(row).toContainText('使用者');
      await expect(row).toContainText('正常');
      await shot(page, '33-users', width);
      await row.locator('.name').click({ force: true }); // what covers the row takes it
      const dialog = page.getByRole('dialog');
      await expect(dialog).toContainText('假登入');
      await shot(page, 'H13-sheet', width);
      await dialog.getByTestId('sheet-role').selectOption({ label: '主辦人' });
      await dialog.getByRole('button', { name: '變更角色' }).click();
      await expect(dialog).toContainText(`把「kai-${stamp}」改為主辦人？`);
      await dialog.getByRole('button', { name: '改為主辦人' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(row).toContainText('主辦人');
    });

    await test.step('34-1, 34-2, 35-1 both admin lists keep their columns', async () => {
      const lefts: number[][] = [];
      for (const path of ['group-buys', 'events']) {
        await page.goto(`/admin/${path}`);
        const enter = page.getByRole('link', { name: /^進入管理：/ }).first();
        await expect(enter).toBeVisible();
        expect(await css(enter, 'border-top-color')).not.toBe(
          await css(page.locator('.card'), 'border-top-color'),
        );
        expect(await css(enter, 'font-weight')).toBe('700');
        lefts.push(
          await page
            .locator('thead th')
            .evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().left))),
        );
        await shot(page, `34-${path}`, width);
      }
      if (!phone) expect(lefts[0]).toEqual(lefts[1]);
    });

    await test.step('36-1, 37-1 templates and announcements', async () => {
      await page.goto('/admin/templates');
      await expect(page.getByRole('heading', { name: '匯率進位模板' })).toBeVisible();
      const rate = page.locator('td[data-label="匯率"]');
      if (phone && (await rate.count()) > 0) {
        const weight = await rate
          .first()
          .evaluate((el) => getComputedStyle(el, '::before').fontWeight);
        expect(weight).toBe('400');
      }
      await shot(page, '36-templates', width);
      await page.goto('/admin/announcements');
      if (phone) return;
      await expect(page.getByText('到這個時間才會出現')).toBeVisible();
      const fields = page.locator('.times ui-field');
      expect((await boxOf(fields.nth(0))).bottom).toBe((await boxOf(fields.nth(1))).bottom);
      await shot(page, '37-announcements', width);
    });
  });
}
