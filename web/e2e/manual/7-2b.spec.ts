import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2b (GB-23, EV-05): organizer contacts. The organizer fills them
// in on the group buy settings and the event settings and saves; five rows at
// most. Until the audience is widened only people with an order or a
// registration see them (on the order page and the event page, never on
// /g/:id); once it is 「所有人」 a guest sees them on /g/:id and /e/:id.
// Screenshots at 390 and 1360 go to e2e/screenshots/7-2b/.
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
  await page.screenshot({ path: `e2e/screenshots/7-2b/${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

const payment = { cashEnabled: true, transferEnabled: true, transferInstructions: '玉山（808）' };
const HEADING = '主辦人聯絡方式';

/** The editing block of a settings page. */
const block = (page: Page) => page.locator('app-organizer-contacts-block');
const rows = (page: Page) => block(page).getByTestId('contact-row');

async function fillRow(row: Locator, platform: string, handle: string, label?: string) {
  if (label !== undefined) await row.getByLabel('稱呼').fill(label);
  await row.getByLabel('平台').selectOption({ label: platform });
  await row.getByLabel('帳號').fill(handle);
}

async function save(page: Page) {
  await page.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(page.getByText('已儲存', { exact: true })).toBeVisible();
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`7-2b organizer contacts at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(240_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const organizer = `甲-${stamp}`;
    await page.setViewportSize({ width, height });
    await signIn(page, organizer, 'organizer');

    const g = 'GroupBuyService/';
    const gb = (
      await rpc(page.request, origin, `${g}CreateGroupBuy`, {
        settings: {
          title: `冬季零食 ${stamp}`,
          deadline: new Date(Date.now() + 40 * DAY).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.2',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment,
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      })
    ).groupBuy.id as string;
    const product = (
      await rpc(page.request, origin, `${g}AddProduct`, {
        groupBuyId: gb,
        product: { name: '白色戀人', priceOriginal: '1600', specs: [{ name: '' }] },
      })
    ).product as { specs: { id: string }[] };
    await rpc(page.request, origin, `${g}UpdateGroupBuyStatus`, {
      id: gb,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const e = 'EventService/';
    const start = Date.now() + 30 * DAY;
    const ev = (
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
      id: ev.id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    const eventItem = (
      (await rpc(page.request, origin, `${e}GetEvent`, { id: ev.id })).items as { id: string }[]
    )[0].id;

    // The group buy settings: a row starts with the organizer's name; five at most.
    await page.goto(`/manage/g/${gb}/settings`);
    await expect(block(page).getByRole('heading', { name: `${HEADING}（選填）` })).toBeVisible();
    await expect(rows(page)).toHaveCount(0);
    await expect(block(page).getByRole('radio')).toHaveCount(0);
    const add = block(page).getByRole('button', { name: '新增聯絡方式' });
    await add.click();
    await expect(rows(page).first().getByLabel('稱呼')).toHaveValue(organizer);
    await fillRow(rows(page).nth(0), 'LINE', 'an_buygo', '小安');
    await add.click();
    await fillRow(rows(page).nth(1), 'Discord', 'buygo#1234', '客服');
    for (let i = 2; i < 5; i++) await add.click();
    await expect(rows(page)).toHaveCount(5);
    await expect(add).toBeDisabled();
    await expect(block(page)).toContainText('最多 5 個');
    await shot(page, 'gb-settings-five', width, height);
    for (const n of [5, 4, 3]) {
      await block(page)
        .getByRole('button', { name: `移除聯絡方式 ${n}` })
        .click();
    }
    await expect(rows(page)).toHaveCount(2);
    await expect(add).toBeEnabled();
    await expect(block(page).getByRole('radio', { name: '已下單的人' })).toBeChecked();
    await expect(block(page)).toContainText('等於公開：沒登入的人也看得到');
    await save(page);
    await shot(page, 'gb-settings', width, height);
    await page.reload();
    await expect(rows(page)).toHaveCount(2);
    await expect(rows(page).nth(1).getByLabel('帳號')).toHaveValue('buygo#1234');

    // The event settings.
    await page.goto(`/manage/e/${ev.id}/settings`);
    await expect(block(page).getByRole('heading', { name: `${HEADING}（選填）` })).toBeVisible();
    await block(page).getByRole('button', { name: '新增聯絡方式' }).click();
    await fillRow(rows(page).nth(0), 'LINE', 'an_buygo', '小安');
    await expect(block(page).getByRole('radio', { name: '已報名的人' })).toBeChecked();
    for (let i = 1; i < 5; i++)
      await block(page).getByRole('button', { name: '新增聯絡方式' }).click();
    await expect(block(page).getByRole('button', { name: '新增聯絡方式' })).toBeDisabled();
    for (const n of [5, 4, 3, 2]) {
      await block(page)
        .getByRole('button', { name: `移除聯絡方式 ${n}` })
        .click();
    }
    await save(page);
    await shot(page, 'event-settings', width, height);

    // Others: with the default audience a guest and a member without an order see none.
    const context = await browser.newContext({ baseURL });
    const guest = await context.newPage();
    await guest.setViewportSize({ width, height });
    const mia = await context.newPage();
    await mia.setViewportSize({ width, height });
    await signIn(mia, `Mia-${stamp}`, 'user');
    const shown = (p: Page) => p.getByTestId('organizer-contacts');
    for (const [who, p] of [
      ['guest', guest],
      ['member without an order', mia],
    ] as const) {
      await p.goto(`/g/${gb}`);
      await expect(p.getByRole('heading', { level: 1 }), who).toBeVisible();
      await expect(shown(p), who).toHaveCount(0);
      await p.goto(`/e/${ev.id}`);
      await expect(p.getByRole('heading', { level: 1 }), who).toBeVisible();
      await expect(shown(p), who).toHaveCount(0);
    }

    // A member with an order sees them on the order page, not on /g/:id.
    await rpc(mia.request, origin, `${g}SaveMyOrder`, {
      groupBuyId: gb,
      items: [{ specId: product.specs[0].id, quantity: 1 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'mia' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });
    await mia.goto(`/g/${gb}/order`);
    await expect(shown(mia)).toContainText('小安');
    await expect(shown(mia)).toContainText('LINE · an_buygo');
    await expect(shown(mia)).toContainText('Discord · buygo#1234');
    await shot(mia, 'order-contacts', width, height);
    await mia.goto(`/g/${gb}`);
    await expect(mia.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(shown(mia)).toHaveCount(0);

    // A member with a registration sees them on the event page.
    await rpc(mia.request, origin, `${e}SaveMyRegistration`, {
      eventId: ev.id,
      items: [{ eventItemId: eventItem, quantity: 1 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'mia' },
    });
    await mia.goto(`/e/${ev.id}`);
    await expect(shown(mia)).toContainText('LINE · an_buygo');
    await shot(mia, 'event-contacts', width, height);

    // 「所有人」: a guest sees them too.
    for (const [path, radio] of [
      [`/manage/g/${gb}/settings`, '已下單的人'],
      [`/manage/e/${ev.id}/settings`, '已報名的人'],
    ]) {
      await page.goto(path);
      await expect(block(page).getByRole('radio', { name: radio })).toBeChecked();
      await block(page)
        .getByRole('radio', { name: /^所有人/ })
        .check();
      await save(page);
    }
    await guest.goto(`/g/${gb}`);
    await expect(shown(guest)).toContainText('LINE · an_buygo');
    await expect(shown(guest)).toContainText('Discord · buygo#1234');
    await shot(guest, 'gb-guest', width, height);
    await guest.goto(`/e/${ev.id}`);
    await expect(shown(guest)).toContainText('LINE · an_buygo');
    await shot(guest, 'event-guest', width, height);

    // Last, because the page then has unsaved changes: a row left half empty is not saved, and says what is missing.
    await page.goto(`/manage/g/${gb}/settings`);
    await block(page).getByRole('button', { name: '新增聯絡方式' }).click();
    await page.getByRole('button', { name: '儲存', exact: true }).click();
    await expect(rows(page).nth(2)).toContainText('請選擇平台');
    await expect(rows(page).nth(2)).toContainText('請填帳號');
    await shot(page, 'gb-settings-error', width, height);
    await context.close();
  });
}
