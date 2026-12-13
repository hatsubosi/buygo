import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2, part 4 (docs/ux-review.md H1, H4, H10-H12 and the 1-x to 16-x
// items marked 第四批): what members see. Where a sign-in leads, the product
// that lights up, the notice, the pickup, why an order or a registration can
// no longer be cancelled, the registration shown before its form. Screenshots
// at 390 and 1360 go to e2e/screenshots/7-2/. Needs the dev login; makes its
// own data.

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

const css = (page: Page, selector: string, property: string) =>
  page
    .locator(selector)
    .first()
    .evaluate((el, p) => getComputedStyle(el).getPropertyValue(p), property);

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  const phone = width < 768;

  test(`7-2 the members' pages at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(240_000);
    page.setDefaultTimeout(10_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await page.goto(`/auth/dev/login?name=an-${stamp}&role=sysadmin&redirect=/`);
    await expect(page).toHaveURL(/\/$/);

    const title = `冬季零食 ${stamp}`;
    const deadline = new Date(Date.now() + 15 * DAY + 60_000).toISOString();
    const G = 'GroupBuyService/';
    const E = 'EventService/';
    const g = (
      await rpc(page.request, origin, `${G}CreateGroupBuy`, {
        settings: {
          title,
          deadline,
          noticeText: '價格已含代購費與海外運費。\n下單後不能退換。',
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: { cashEnabled: true },
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_HOME', fee: 120 },
          ],
        },
      })
    ).groupBuy.id as string;
    const add = (product: object) =>
      rpc(page.request, origin, `${G}AddProduct`, { groupBuyId: g, product });
    const plain = (
      await add({
        name: '白色戀人 18 枚入',
        priceOriginal: '1600',
        specs: [{ name: '', perPersonLimit: 2, maxQuantity: 10 }],
      })
    ).product.id as string;
    const shirt = (
      await add({
        name: 'HEATTECH 圓領長袖',
        priceOriginal: '1400',
        specs: ['黑 S', '黑 M', '白 S'].map((name) => ({ name })),
      })
    ).product.id as string;
    await rpc(page.request, origin, `${G}UpdateGroupBuyStatus`, {
      id: g,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    const event = async (name: string, allowModification: boolean) => {
      const { event: made } = await rpc(page.request, origin, `${E}CreateEvent`, {
        settings: {
          title: name,
          startTime: new Date(Date.now() + 30 * DAY).toISOString(),
          endTime: new Date(Date.now() + 30 * DAY + DAY / 6).toISOString(),
          location: '台北市中山區 骰子工坊（B1 包場）',
          registrationDeadline: deadline,
          allowModification,
          payment: { cashEnabled: true },
        },
        items: [
          { name: '入場', price: 300, allowMultiple: true },
          { name: '午餐便當', price: 150 },
        ],
      });
      await rpc(page.request, origin, `${E}UpdateEventStatus`, {
        id: made.id,
        status: 'LIFECYCLE_STATUS_OPEN',
      });
      return made.id as string;
    };
    const e = await event(`桌遊聚會 ${stamp}`, true);
    const fixed = await event(`讀書會 ${stamp}`, false);

    const context = await browser.newContext({ baseURL, viewport: { width, height } });
    const mia = await context.newPage();
    mia.setDefaultTimeout(10_000);

    await test.step('1-1, 1-2, 1-3 the sign-in names where it leads', async () => {
      for (const [path, name] of [
        [`/g/${g}`, title],
        [`/e/${e}`, `桌遊聚會 ${stamp}`],
      ]) {
        await mia.goto(`/login?redirect=${path}`);
        await expect(mia.getByRole('main').getByTestId('destination')).toContainText(name);
      }
      await expect(mia.getByTestId('destination')).toContainText('你正要前往');
      expect(await css(mia, 'a.back', 'text-decoration-line')).toBe('underline');
      await shot(mia, '1-1-login', width);
      await mia.goto('/login?redirect=/g/00000000-0000-7000-8000-000000000000');
      await expect(mia.getByRole('link', { name: /登入$/ }).first()).toBeVisible();
      await expect(mia.getByTestId('destination')).toHaveCount(0);
    });

    await mia.goto(`/auth/dev/login?name=mia-${stamp}&role=user&redirect=/g/${g}`);
    const card = mia.getByTestId(`product-${plain}`);

    await test.step('H1, 3-1, 3-2, 3-3 the group buy page', async () => {
      await expect(card.getByRole('link', { name: '詳情', exact: true })).toBeVisible();
      await expect(card.locator('.sub')).toHaveText(/每人限購 2\s*詳情/);
      const edge = () => card.evaluate((el) => getComputedStyle(el).borderTopColor);
      const before = await edge();
      const boxBefore = await card.boundingBox();
      await card.getByRole('button', { name: /^增加/ }).click();
      await expect.poll(edge).not.toBe(before);
      expect(await card.boundingBox()).toEqual(boxBefore);
      const specs = mia.getByTestId(`product-${shirt}`);
      const shirtEdge = await specs.evaluate((el) => getComputedStyle(el).borderTopColor);
      await specs.getByRole('button', { name: '增加 黑 S' }).click();
      const spec = specs.locator('app-spec-choice').first();
      // The same frame on the spec's cell as on the whole plain card.
      await expect
        .poll(() => spec.evaluate((el) => getComputedStyle(el).borderTopColor))
        .toBe(await edge());
      expect(await specs.evaluate((el) => getComputedStyle(el).borderTopColor)).toBe(shirtEdge);
      if (!phone) {
        // Name and stepper share a row.
        const name = (await spec.locator('.name').boundingBox())!;
        const stepper = (await spec.locator('ui-stepper').boundingBox())!;
        expect(stepper.x).toBeGreaterThan(name.x + 30);
        expect(stepper.y).toBeLessThan(name.y + name.height);
      }
      await shot(mia, 'H1-shop', width);
      await mia.getByRole('button', { name: '下一步：注意事項' }).filter({ visible: true }).click();
      await expect(mia).toHaveURL(/\/notice$/);
    });

    await test.step('5-1, 5-2 the notice', async () => {
      const tag = mia.locator('ui-tag', { hasText: '開放中 · 還有 15 天' });
      await expect(tag).toBeVisible();
      await expect(mia.locator('section.card').filter({ has: tag })).toHaveCount(0);
      const frame = mia.locator('ui-choice label');
      const color = () => frame.evaluate((el) => getComputedStyle(el).borderTopColor);
      const before = await color();
      // The frame takes the click, also away from the box and the words.
      const box = (await frame.boundingBox())!;
      await mia.mouse.click(box.x + box.width - 6, box.y + 6);
      await expect(mia.getByRole('checkbox')).toBeChecked();
      expect(await color()).not.toBe(before);
      await shot(mia, '5-2-notice', width);
      await mia.getByRole('button', { name: '同意並繼續' }).click();
    });

    await test.step('6-1 the pickup names read as choices', async () => {
      await expect(mia.locator('.option')).toHaveCount(2);
      const text = await css(mia, 'h1', 'color');
      expect(await css(mia, '.option__name', 'color')).toBe(text);
      await mia.getByRole('radio').first().check();
      await mia.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
      await mia.getByRole('textbox', { name: 'ID', exact: true }).fill('mia');
      await shot(mia, '6-1-checkout', width);
      await mia.getByRole('button', { name: '確認訂單內容' }).click();
    });

    await test.step('7-1, 7-4, 7-5 the confirm page', async () => {
      await expect(mia.locator('dd', { hasText: '面交（限雙北）' })).toBeVisible();
      await expect(mia.getByText('（面交（限雙北））')).toHaveCount(0);
      expect(await css(mia, '.head a', 'text-decoration-line')).toBe('underline');
      const selected = await css(mia, '.timing', 'background-color');
      expect(selected).not.toBe(await css(mia, '.card:not(.timing)', 'background-color'));
      await mia.locator('.timing').scrollIntoViewIfNeeded();
      await shot(mia, '7-1-confirm', width);
      await mia.getByRole('button', { name: '送出訂單' }).click();
      await expect(mia).toHaveURL(new RegExp(`/g/${g}/order$`));
    });

    await test.step('8-1, 8-3 the order, and why it cannot be cancelled', async () => {
      const locked = mia.getByTestId('locked');
      await expect(mia.getByRole('button', { name: '取消訂單' })).toBeVisible();
      await expect(locked).toHaveCount(0);
      const right = async (selector: string) => {
        const b = (await mia.locator(selector).first().boundingBox())!;
        return b.x + b.width;
      };
      expect(Math.abs((await right('.facts dd')) - (await right('.line dd')))).toBeLessThan(1);
      expect(await css(mia, '.facts dd', 'text-align')).toBe('right');

      const order = (await rpc(mia.request, origin, `${G}GetMyGroupBuyOrder`, { groupBuyId: g }))
        .order as { id: string };
      const paid = await rpc(mia.request, origin, `${G}AddMyPayment`, {
        orderId: order.id,
        payment: {
          method: 'PAYMENT_METHOD_CASH',
          amount: 100,
          paidAt: new Date().toISOString(),
        },
      });
      await rpc(page.request, origin, `${G}ConfirmPayment`, {
        paymentId: paid.order.payments[0].id,
        expectedAmount: 100,
      });
      await mia.reload();
      await expect(mia.getByRole('link', { name: '修改訂單' })).toBeVisible();
      await expect(mia.getByRole('button', { name: '取消訂單' })).toHaveCount(0);
      await expect(locked).toHaveText(
        `主辦人已經確認收到付款，不能自己取消訂單；要取消請聯絡主辦人（an-${stamp}）。`,
      );
      await locked.scrollIntoViewIfNeeded();
      await shot(mia, '8-3-order', width);
    });

    const item = (name: string) => mia.getByTestId('event-item').filter({ hasText: name });

    await test.step('H4, H10, H12, 10-1 the event form', async () => {
      await mia.goto(`/e/${e}`);
      const place = mia.getByText('台北市中山區 骰子工坊（B1 包場）', { exact: true });
      await expect(place).toBeVisible();
      const lunch = mia.getByRole('checkbox', { name: '報名 午餐便當' });
      const box = (await item('午餐便當').boundingBox())!;
      // Every part of the card: its name, its edge, its tag.
      await mia.mouse.click(box.x + 20, box.y + 14);
      await expect(lunch).toBeChecked();
      await mia.mouse.click(box.x + box.width / 2, box.y + box.height - 5);
      await expect(lunch).not.toBeChecked();
      const tag = (await item('午餐便當').getByText(/已報/).boundingBox())!;
      await mia.mouse.click(tag.x + 5, tag.y + 5);
      await expect(lunch).toBeChecked();
      await lunch.click();
      await expect(lunch).not.toBeChecked();
      await lunch.check();
      // A card with a stepper does nothing elsewhere.
      await item('入場').getByText('NT$300').click();
      await expect(mia.getByRole('textbox', { name: '入場 名額數' })).toHaveValue('0');
      await mia.getByRole('button', { name: '增加 入場' }).click();
      const check = (await lunch.boundingBox())!;
      const stepper = (await item('入場').locator('ui-stepper .box').boundingBox())!;
      expect(Math.abs(check.x + check.width - stepper.x - stepper.width)).toBeLessThan(1);
      const amounts = (await mia.getByTestId('bar-amounts').boundingBox())!;
      const button = (await mia.getByRole('button', { name: '報名', exact: true }).boundingBox())!;
      expect(button.y - amounts.y - amounts.height).toBeGreaterThanOrEqual(11.5);
      await shot(mia, 'H4-event-new', width);
      await mia.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
      await mia.getByRole('textbox', { name: 'ID', exact: true }).fill('mia');
      await mia.getByRole('button', { name: '報名', exact: true }).click();
    });

    await test.step('H11 the registration first, its form on request', async () => {
      const revise = mia.getByRole('button', { name: '修改報名' });
      const save = mia.getByRole('button', { name: '儲存修改' });
      const heading = mia.getByRole('heading', { name: '修改報名' });
      await expect(mia.getByTestId('registered')).toContainText('應付 NT$450');
      await expect(item('入場')).toContainText('×1');
      await expect(mia.getByText('LINE · mia')).toBeVisible();
      await expect(mia.locator('form, footer.bar')).toHaveCount(0);
      await shot(mia, 'H11-registered', width);
      await revise.click();
      await expect(heading).toBeFocused();
      expect(await mia.evaluate(() => window.scrollY)).toBe(0);
      await expect(save).toBeDisabled();
      await expect(mia.getByLabel('ID', { exact: true })).toHaveCount(0);
      await mia.getByRole('button', { name: '增加 入場' }).click();
      await expect(save).toBeEnabled();
      await shot(mia, 'H11-revising', width);
      await mia.getByRole('button', { name: '取消修改' }).click();
      await expect(item('入場')).toContainText('×1');
      await expect(mia.getByRole('heading', { level: 1 })).toBeFocused();

      await revise.click();
      await expect(save).toBeDisabled();
      await mia.getByRole('button', { name: '修改聯絡方式' }).click();
      await expect(mia.getByLabel('聯絡方式')).toBeFocused();
      await mia.getByLabel('ID', { exact: true }).fill('mia2');
      await save.click();
      await expect(mia.getByText('LINE · mia2')).toBeVisible();
      await expect(mia.locator('form, footer.bar')).toHaveCount(0);
    });

    await test.step('10-3, 10-4 a registration that cannot be changed', async () => {
      const { items } = await rpc(mia.request, origin, `${E}GetEvent`, { id: fixed });
      await rpc(mia.request, origin, `${E}SaveMyRegistration`, {
        eventId: fixed,
        items: [{ eventItemId: items[0].id, quantity: 1 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'mia' },
      });
      await mia.goto(`/e/${fixed}`);
      const why = mia.locator('.locked');
      await expect(why).toHaveText(
        `主辦人不開放自行修改或取消報名；要調整請聯絡主辦人（an-${stamp}）。`,
      );
      expect(await css(mia, '.locked', 'border-top-width')).toBe('1px');
      await shot(mia, '10-3-locked', width);
      await rpc(page.request, origin, `${E}UpdateEventStatus`, {
        id: fixed,
        status: 'LIFECYCLE_STATUS_CLOSED',
      });
      await mia.reload();
      await expect(why).toContainText('報名已截止，無法修改或取消報名');
    });

    await test.step('12-1, 12-2 the invite', async () => {
      const made = await rpc(page.request, origin, `${G}CreateManagerInvite`, { groupBuyId: g });
      const token = made.token as string;
      await mia.goto(`/invite/${token}`);
      const accept = mia.getByRole('button', { name: '接受' });
      await expect(accept).toBeVisible();
      if (phone) {
        const box = (await accept.boundingBox())!;
        const inner = (await mia.locator('.actions').boundingBox())!;
        expect(box.height).toBe(48);
        expect(Math.abs(box.width - inner.width)).toBeLessThan(1);
      }
      await shot(mia, '12-1-invite', width);
      if (phone) {
        const back = (await mia.locator('a.back').boundingBox())!;
        const color = await css(mia, 'a.back', 'color');
        await mia.goto(`/g/${g}`);
        const usual = (await mia.locator('a.back').boundingBox())!;
        expect([back.x, back.y]).toEqual([usual.x, usual.y]);
        expect(color).toBe(await css(mia, 'a.back', 'color'));
      }
    });

    await test.step('2-1 the phone home names each list once', async () => {
      await mia.goto('/');
      const heading = mia.locator('#list-title');
      await expect(heading).toBeAttached();
      // The stack's own data: more than one open group buy and event.
      await expect(mia.locator('.pane-switch')).toBeVisible({ visible: phone });
      if (phone) {
        expect((await heading.boundingBox())!.height).toBeLessThanOrEqual(1);
      } else {
        expect((await heading.boundingBox())!.height).toBeGreaterThan(15);
      }
      await shot(mia, '2-1-home', width);
    });

    await test.step('2-2 nothing open: a quiet card', async () => {
      // Empty answers: no bytes is an empty message.
      for (const list of ['GetHomeFeatured', 'ListGroupBuys', 'ListEvents']) {
        await mia.route(`**/api/buygo.v1.*/${list}`, (route) =>
          route.fulfill({ status: 200, contentType: 'application/proto', body: '' }),
        );
      }
      await mia.goto('/');
      await expect(mia.getByRole('heading', { name: /^目前沒有開放中的/ })).toBeVisible();
      expect(await css(mia, 'section.empty', 'background-image')).toMatch(/^linear-gradient/);
      await shot(mia, '2-2-home-empty', width);
    });

    await context.close();
  });
}
