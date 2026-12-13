import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2, part 3 (docs/ux-review.md C5-C13, C15, C17, H5, H7): what
// every page shares. Scrolling and focus when the page changes, the tab's
// title, the save bar and the question before leaving a form, one way back on
// a phone's sub-pages, 44px to tap. Screenshots at 390 and 1360 go to
// e2e/screenshots/7-2/. Needs the dev login; makes its own data.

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

const scrollY = (page: Page) => page.evaluate(() => window.scrollY);

/** The control takes taps on at least 44px across and 44px down, through its middle. */
async function takes44(target: Locator) {
  await target.scrollIntoViewIfNeeded();
  const [across, down] = await target.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const x = r.left + r.width / 2;
    const y = r.top + r.height / 2;
    const own = el.closest('label') ?? el;
    const reach = (dx: number, dy: number) => {
      let n = 0;
      while (n < 400 && own.contains(document.elementFromPoint(x + dx * n, y + dy * n))) n += 0.5;
      return n;
    };
    return [reach(-1, 0) + reach(1, 0), reach(0, -1) + reach(0, 1)];
  });
  const name = (await target.getAttribute('aria-label')) ?? (await target.innerText());
  expect(across, `${name}: px across`).toBeGreaterThanOrEqual(44);
  expect(down, `${name}: px down`).toBeGreaterThanOrEqual(44);
}

/** Nothing (a fixed bar, a message) lies over the middle of the control. */
async function uncovered(target: Locator) {
  await expect
    .poll(() =>
      target.evaluate((el) => {
        const r = el.getBoundingClientRect();
        const hit = document.elementFromPoint(r.left + r.width / 2, r.bottom - 2);
        return !!hit && el.contains(hit);
      }),
    )
    .toBe(true);
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  const phone = width < 768;

  test(`7-2 what every page shares at ${width}px`, async ({ page, baseURL }) => {
    test.setTimeout(240_000);
    page.setDefaultTimeout(10_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });
    await page.goto(`/auth/dev/login?name=an-${stamp}&role=sysadmin&redirect=/`);
    await expect(page).toHaveURL(/\/$/);

    const title = `冬季零食 ${stamp}`;
    const deadline = new Date(Date.now() + 40 * DAY).toISOString();
    const G = 'GroupBuyService/';
    const g = (
      await rpc(page.request, origin, `${G}CreateGroupBuy`, {
        settings: {
          title,
          deadline,
          noticeText: '下單後不能退換。',
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交' }],
        },
      })
    ).groupBuy.id as string;
    const products: string[] = [];
    for (let i = 1; i <= 14; i++) {
      const added = await rpc(page.request, origin, `${G}AddProduct`, {
        groupBuyId: g,
        product: { name: `零食 ${i} 號`, priceOriginal: '1600', specs: [{ name: '' }] },
      });
      products.push(added.product.id);
    }
    await rpc(page.request, origin, `${G}UpdateGroupBuyStatus`, {
      id: g,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    const eventTitle = `桌遊聚會 ${stamp}`;
    const e = (
      await rpc(page.request, origin, 'EventService/CreateEvent', {
        settings: {
          title: eventTitle,
          startTime: new Date(Date.now() + 50 * DAY).toISOString(),
          endTime: new Date(Date.now() + 50 * DAY + DAY / 6).toISOString(),
          registrationDeadline: deadline,
          payment: { cashEnabled: true },
        },
        items: [{ name: '入場', price: 100 }],
      })
    ).event.id as string;
    await rpc(page.request, origin, 'EventService/UpdateEventStatus', {
      id: e,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const h1 = (name: string | RegExp) => page.getByRole('heading', { level: 1, name });
    const bar = page.locator('.bar').filter({ visible: true });

    await test.step('C17 one thing to do: the main button', async () => {
      for (const [url, label] of [
        [`/g/${g}/order/pay`, '去選商品'],
        [`/e/${e}/pay`, '去報名'],
      ]) {
        await page.goto(url);
        await expect(page.getByRole('link', { name: label })).toHaveClass(/ui-btn--primary/);
      }
      await shot(page, 'C17-empty', width);
    });

    await test.step('H5, C8 the next page opens at the top, back returns to the place', async () => {
      await page.goto(`/g/${g}`);
      const low = page.getByTestId(`product-${products[12]}`);
      await low.scrollIntoViewIfNeeded();
      await page.mouse.wheel(0, 150);
      await expect.poll(() => scrollY(page)).toBeGreaterThan(300);
      await takes44(low.getByRole('link', { name: '詳情', exact: true }));
      await page.waitForTimeout(200);
      const left = await scrollY(page);
      expect(left).toBeGreaterThan(300);
      await low.getByRole('link', { name: '詳情', exact: true }).click();
      await expect(h1('零食 13 號')).toBeFocused();
      expect(await scrollY(page)).toBe(0);
      await expect(page).toHaveTitle('零食 13 號・BuyGo');
      await page.goBack();
      await expect(h1(title)).toBeFocused();
      await expect.poll(async () => Math.abs((await scrollY(page)) - left)).toBeLessThanOrEqual(1);
      await expect(page).toHaveTitle(`${title}・BuyGo`);
      // Slow data: the place is still found once the page is long enough.
      await page.goForward();
      await expect(h1('零食 13 號')).toBeVisible();
      await page.route('**/api/buygo.v1.GroupBuyService/GetGroupBuy', async (route) => {
        await new Promise((r) => setTimeout(r, 700));
        await route.continue();
      });
      const answered = page.waitForResponse(/GetGroupBuy$/);
      await page.goBack();
      await answered;
      await expect(h1(title)).toBeVisible();
      await expect.poll(async () => Math.abs((await scrollY(page)) - left)).toBeLessThanOrEqual(1);
      await page.unrouteAll({ behavior: 'wait' });
    });

    await test.step('C8, C9, C10, C11 through the order', async () => {
      await page.goto(`/g/${g}`);
      await page.getByRole('button', { name: '增加 零食 1 號' }).click();
      await page
        .getByRole('button', { name: /^下一步/ })
        .filter({ visible: true })
        .click();
      await expect(page).toHaveURL(/\/notice$/);
      await expect(page.locator('h1, h2').filter({ visible: true }).first()).toBeFocused();
      await expect(page).toHaveTitle(`注意事項・${title}・BuyGo`);
      await page.getByText('我已閱讀並同意').click();
      await page.getByRole('button', { name: '同意並繼續' }).click();
      await expect(page).toHaveURL(/\/checkout$/);
      await expect(page.locator('h1')).toBeFocused();
      expect(await scrollY(page)).toBe(0);
      await expect(page).toHaveTitle(`取貨與聯絡・${title}・BuyGo`);
      for (const text of await page.locator('.ui-field__name').allInnerTexts()) {
        expect(text).not.toMatch(/\s（選填）/);
      }
      await shot(page, 'C15-checkout', width);
      await page
        .getByRole('radio', { name: /自取|面交/ })
        .first()
        .check();
      await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
      await page.getByLabel('ID', { exact: true }).fill('ming');
      await page.getByRole('button', { name: '確認訂單內容' }).click();
      await expect(page).toHaveURL(/\/confirm$/);
      await expect(page.locator('h1')).toBeFocused();
      const see = page.getByRole('link', { name: '查看', exact: true });
      await takes44(page.getByRole('link', { name: '修改' }).first());
      await page.evaluate(() => window.scrollTo(0, 0));
      await see.focus();
      await uncovered(see);
      await takes44(see);
      await page.getByRole('button', { name: '送出訂單' }).click();
      await expect(page).toHaveURL(/\/order$/);
      await expect(page.locator('h1')).toBeFocused();
    });

    await test.step('C9 the message stays clear of the fixed button', async () => {
      const toast = page.locator('.ui-toast').first();
      await page.getByRole('link', { name: '回報付款' }).first().click();
      await expect(page).toHaveURL(/\/pay$/);
      await expect(toast).toBeVisible();
      await uncovered(page.getByRole('button', { name: '送出，等待確認' }));
      await shot(page, 'C9-toast', width);
      await page.getByRole('button', { name: '送出，等待確認' }).click();
      await expect(page).toHaveURL(/\/order$/);
      await expect(page).toHaveTitle(`我的訂單・${title}・BuyGo`);
    });

    await test.step('C12 text buttons start where the card content does', async () => {
      const edit = page.locator('.payment__actions a').first();
      const x = (await edit.boundingBox())!.x;
      const card = (await page.locator('.payment').first().boundingBox())!.x;
      const inner = await page
        .locator('.payment')
        .first()
        .evaluate((el) => parseFloat(getComputedStyle(el).paddingLeft));
      expect(Math.abs(x - card - inner)).toBeLessThanOrEqual(1);
      await takes44(edit);
      await takes44(page.locator('.payment__actions button').first());
      await edit.scrollIntoViewIfNeeded();
      await shot(page, 'C12-order', width);
    });

    await test.step('C8, C9, C10 registering for the event', async () => {
      await page.goto(`/e/${e}`);
      await expect(page).toHaveTitle(`${eventTitle}・BuyGo`);
      await takes44(page.getByRole('checkbox', { name: '報名 入場' }));
      await page.getByRole('checkbox', { name: '報名 入場' }).check();
      await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
      await page.getByLabel('ID', { exact: true }).fill('ming');
      await page.evaluate(() => window.scrollTo(0, 0));
      const note = page.getByRole('textbox', { name: /備註/ });
      await note.focus();
      await uncovered(note);
      await shot(page, 'C9-event-note', width);
      await bar.getByRole('button', { name: /報名/ }).click();
      await expect(page.locator('.ui-toast')).toContainText('已報名');
      await expect(h1(eventTitle)).toBeFocused();
      expect(await scrollY(page)).toBe(0);
    });

    await test.step('C5 the current tab stays in view beside the pending count', async () => {
      for (const [path, label] of [
        ['settings', '設定'],
        ['costs', '費用與獲利'],
      ]) {
        await page.goto(`/manage/g/${g}/${path}`);
        await expect(page.locator('nav.tabs .count')).toContainText('1 待確認');
        await expect(page).toHaveTitle(`${label}・${title}・BuyGo`);
        await expect
          .poll(() =>
            page.locator('nav.tabs').evaluate((nav) => {
              const tab = nav.querySelector('[aria-current="page"]')!.getBoundingClientRect();
              const box = nav.getBoundingClientRect();
              return tab.left >= box.left - 0.5 && tab.right <= box.right + 0.5;
            }),
          )
          .toBe(true);
        await expect(page.locator('ui-skeleton')).toHaveCount(0);
        await shot(page, `C5-${path}`, width);
      }
    });

    const save = (name: string) => page.getByRole('button', { name, exact: true });
    const ask = page.getByRole('dialog', { name: '還沒儲存，要離開嗎？' });

    await test.step('C6 saving is always in reach, and leaving asks first', async () => {
      await page.goto('/manage');
      for (const [link, url, button, field] of [
        ['開新團購', '/manage/g/new', '建立團購', '標題'],
        ['開新活動', '/manage/e/new', '建立活動', '活動名稱'],
      ]) {
        await page.getByRole('link', { name: link }).first().click();
        await expect(page).toHaveURL(new RegExp(`${url}$`));
        await expect(h1(link)).toBeFocused();
        await expect(page).toHaveTitle(`${link}・BuyGo`);
        // Nothing filled in: leaves at once.
        await page.getByRole('link', { name: '我經營的' }).filter({ visible: true }).last().click();
        await expect(page).toHaveURL(/\/manage$/);
        await page.getByRole('link', { name: link }).first().click();
        await page.getByLabel(field, { exact: true }).fill('填到一半');
        await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
        await expect(save(button)).toBeInViewport();
        await uncovered(save(button));
        await shot(page, `C6-${url.split('/')[2]}-new`, width);
        await page.goBack();
        await expect(ask).toBeVisible();
        await shot(page, `C6-${url.split('/')[2]}-ask`, width);
        await ask.getByRole('button', { name: '取消' }).click();
        await expect(page).toHaveURL(new RegExp(`${url}$`));
        await expect(page.getByLabel(field, { exact: true })).toHaveValue('填到一半');
        // Staying kept the history: the same 「上一頁」 still leads to /manage.
        await page.goBack();
        await ask.getByRole('button', { name: '離開' }).click();
        await expect(page).toHaveURL(/\/manage$/);
      }
    });

    await test.step('C6 the settings pages', async () => {
      for (const [base, field] of [
        [`/manage/g/${g}`, '標題'],
        [`/manage/e/${e}`, '活動名稱'],
      ]) {
        await page.goto(`${base}/settings`);
        await page.getByLabel(field, { exact: true }).fill(`${title} 改`);
        await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
        await uncovered(save('儲存'));
        await shot(page, `C6${base.slice(7, 9).replace('/', '-')}-settings`, width);
        await page.locator('nav.tabs a').first().click();
        await ask.getByRole('button', { name: '取消' }).click();
        await expect(page).toHaveURL(new RegExp(`${base}/settings$`));
        await save('儲存').click();
        await expect(page.locator('.ui-toast').last()).toContainText('已儲存');
        await uncovered(save('儲存'));
        // A field reached with the keyboard stays clear of the save bar.
        const last = page.getByLabel(field, { exact: true });
        await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
        await last.focus();
        await uncovered(last);
        await page.locator('nav.tabs a').first().click();
        await expect(ask).toHaveCount(0);
        await expect(page).not.toHaveURL(/settings$/);
      }
    });

    await test.step('H7, C10 a sub-page has one way back on a phone', async () => {
      const ways = page.locator('a.back').filter({ visible: true });
      const orders = await rpc(page.request, origin, `${G}ListGroupBuyOrders`, {
        groupBuyId: g,
      });
      const order = orders.orders[0].id as string;
      await rpc(page.request, origin, `${G}AddOrderAdjustment`, {
        orderId: order,
        label: '包材',
        amount: 20,
      });
      for (const [path, up, file] of [
        ['progress/batch', '到貨進度', 'H7-batch'],
        ['orders/new', '訂單', 'H7-new'],
        [`orders/${order}`, '訂單', 'H7-adjust'],
        [`orders/${order}/deliver`, '訂單', 'H7-deliver'],
      ]) {
        await page.goto(`/manage/g/${g}/${path}`);
        await expect(page.locator('ui-skeleton')).toHaveCount(0);
        await expect(ways).toHaveCount(1);
        await expect(ways).toHaveText(up);
        await expect(page.locator('nav.tabs')).toBeVisible({ visible: !phone });
        if (file === 'H7-batch') {
          await takes44(page.getByRole('checkbox', { name: '全選' }));
          await takes44(page.getByRole('checkbox', { name: /^選取/ }).first());
        }
        if (file === 'H7-adjust') {
          await takes44(page.locator('[data-adjustment] button').first());
          await takes44(page.locator('[data-adjustment] button').last());
          await page.evaluate(() => window.scrollTo(0, 0));
        }
        await shot(page, file, width);
      }
      await page.goto(`/manage/g/${g}/progress`);
      await page.getByRole('link', { name: /整批推進/ }).click();
      await expect(page.getByRole('heading', { name: '整批推進狀態' })).toBeFocused();
      await ways.click();
      await expect(page).toHaveURL(/\/progress$/);
      await expect(page.getByRole('heading', { level: 2, name: '到貨進度' })).toBeFocused();
    });

    await test.step('C13 heads line up with the content', async () => {
      for (const [url, name, content] of [
        ['/manage', '我經營的', 'h2'],
        ['/manage', '我經營的', 'section'],
        ['/orders', '我的訂單', 'section h2'],
        ['/admin/group-buys', '系統管理', 'nav.tabs'],
      ]) {
        await page.goto(url);
        const x = (await h1(name).boundingBox())!.x;
        const main = page.locator('main');
        await expect(page.locator('ui-skeleton')).toHaveCount(0);
        const at = (await main.locator(content).filter({ visible: true }).first().boundingBox())!.x;
        expect(Math.abs(x - at), url).toBeLessThanOrEqual(1);
        if (!phone) {
          const logo = (await page.locator('.logo').boundingBox())!.x;
          expect(Math.abs(x - logo), url).toBeLessThanOrEqual(1);
        }
        await shot(page, `C13${url.replaceAll('/', '-')}`, width);
      }
    });
  });
}
