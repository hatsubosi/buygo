import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 5-7: the event page and registration. An organizer (甲, dev login)
// opens 12/20 桌遊聚會 with three items (入場 with a cap, 午餐便當 unlimited,
// 紀念骰子 one seat each with a minimum), a two-item discount and a notice.
// 小明 registers on /e/:id (agreeing to the notice), changes the seats,
// reports a payment on /e/:id/pay and cancels. A second event that does not
// let registrants change their registration shows no steppers. Screenshots at
// 1360 and 390 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.EventService/${path}`, {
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
  await page.screenshot({ path: `e2e/screenshots/5-7-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

function settings(title: string, allowModification: boolean, noticeText = '') {
  const start = Date.now() + 30 * DAY;
  return {
    title,
    description: '一起玩桌遊，現場有教學。',
    startTime: new Date(start).toISOString(),
    endTime: new Date(start + 5 * 60 * 60 * 1000).toISOString(),
    location: '台北市中山區 骰子工坊（B1 包場）',
    registrationDeadline: new Date(Date.now() + 28 * DAY).toISOString(),
    allowModification,
    noticeText,
    payment: {
      cashEnabled: true,
      transferEnabled: true,
      transferInstructions: '玉山銀行（808）\n戶名：小安',
    },
  };
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`5-7 event page at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;

    await signIn(page, `甲-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const created = await rpc(page.request, origin, 'CreateEvent', {
      settings: settings('12/20 桌遊聚會', true, '報名後三天內付款。活動前五天起不退費。'),
      items: [
        { name: '入場', price: 300, maxParticipants: 24, allowMultiple: true },
        { name: '午餐便當', price: 150, allowMultiple: true },
        { name: '紀念骰子', price: 80, minParticipants: 8, maxParticipants: 10 },
      ],
      discounts: [{ minDistinctItems: 2, discountAmount: 50 }],
    });
    const id = created.event.id as string;
    await rpc(page.request, origin, 'UpdateEventStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
    const locked = (
      await rpc(page.request, origin, 'CreateEvent', {
        settings: settings('1/10 讀書會', false),
        items: [{ name: '入場', price: 200, allowMultiple: true }],
      })
    ).event.id as string;
    await rpc(page.request, origin, 'UpdateEventStatus', {
      id: locked,
      status: 'LIFECYCLE_STATUS_OPEN',
    });

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', `/e/${id}`);
    await expect(ming).toHaveURL(new RegExp(`/e/${id}$`));

    // Register: 入場 ×1 and 午餐便當 ×1, the discount estimated, the notice agreed.
    await expect(ming.getByRole('heading', { name: '12/20 桌遊聚會' })).toBeVisible();
    await expect(ming.getByText('上限 24 · 已報 0')).toBeVisible();
    await expect(ming.getByText('下限 8，還差 8')).toBeVisible();
    await expect(ming.getByRole('checkbox', { name: '報名 紀念骰子' })).toBeVisible();
    const register = ming.getByRole('button', { name: '報名', exact: true });
    await expect(register).toBeDisabled();
    await ming.getByRole('button', { name: '增加 入場' }).click();
    await ming.getByRole('button', { name: '增加 午餐便當' }).click();
    await expect(ming.getByTestId('discount-hint')).toHaveText(
      '多項目優惠：已選 2 個項目，折 NT$50（估計）。',
    );
    await expect(ming.getByTestId('payable')).toHaveText('NT$400');
    await ming.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await ming.getByLabel('ID').fill('xiaoming');
    await expect(register).toBeDisabled();
    await ming.getByRole('checkbox', { name: '我已閱讀並同意' }).check();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'new', width, height);
    await register.click();
    await expect(ming.getByText('已報名', { exact: true })).toBeVisible();
    const mine = ming.getByTestId('registered');
    await expect(mine).toContainText('應付 NT$400 · 已付 NT$0');
    await expect(ming.getByText('上限 24 · 已報 1')).toBeVisible();
    await expect(ming.getByRole('checkbox', { name: '我已閱讀並同意' })).toHaveCount(0);
    await expect(ming.getByText('你已同意注意事項')).toBeVisible();

    // Change it: one more 入場.
    const save = ming.getByRole('button', { name: '儲存修改' });
    await expect(save).toHaveCount(0);
    await ming.getByRole('button', { name: '修改報名' }).click();
    await expect(save).toBeDisabled();
    await ming.getByRole('button', { name: '增加 入場' }).click();
    await expect(ming.getByTestId('payable')).toHaveText('NT$700');
    await save.click();
    await expect(ming.getByText('已儲存修改')).toBeVisible();
    await expect(mine).toContainText('應付 NT$700');
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'edit', width, height);

    // Report a transfer on /e/:id/pay.
    await ming.getByRole('link', { name: '回報付款' }).click();
    await expect(ming).toHaveURL(new RegExp(`/e/${id}/pay$`));
    await expect(ming.getByText('目前應補 NT$700')).toBeVisible();
    await expect(ming.getByLabel('金額（NT$）')).toHaveValue('700');
    await ming.getByLabel('你的轉帳帳號後五碼').fill('40217');
    await ming.getByLabel('金額（NT$）').fill('300');
    // The toast from saving must not cover the bar in the screenshot.
    await expect(ming.getByText('已儲存修改')).toBeHidden({ timeout: 10_000 });
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'pay', width, height);
    await ming.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(ming).toHaveURL(new RegExp(`/e/${id}$`));
    const payments = ming.getByTestId('payment');
    await expect(payments).toHaveCount(1);
    await expect(payments.first()).toContainText('待確認');
    await expect(payments.first()).toContainText('NT$300');
    const server = (await rpc(ming.request, origin, 'GetMyEventRegistration', { eventId: id }))
      .registration;
    expect(server.payments[0]).toMatchObject({
      method: 'PAYMENT_METHOD_TRANSFER',
      accountLast5: '40217',
      amount: '300',
      status: 'PAYMENT_RECORD_STATUS_PENDING',
    });

    // Cancel, after confirming.
    await ming.getByRole('button', { name: '取消報名' }).click();
    const dialog = ming.getByRole('dialog');
    await expect(dialog).toContainText('取消這筆報名？');
    await dialog.getByRole('button', { name: '取消報名' }).click();
    await expect(ming.getByText('已取消報名')).toBeVisible();
    await expect(mine).toHaveCount(0);
    await expect(ming.getByRole('button', { name: '報名', exact: true })).toBeVisible();
    const after = await rpc(ming.request, origin, 'GetMyEventRegistration', { eventId: id });
    expect(after.registration).toBeUndefined();

    // An event that does not let registrants change: no steppers, no bar.
    await rpc(ming.request, origin, 'SaveMyRegistration', {
      eventId: locked,
      items: [{ eventItemId: (await itemsOf(ming, origin, locked))[0], quantity: 2 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
    });
    await ming.goto(`/e/${locked}`);
    await expect(ming.getByRole('heading', { name: '1/10 讀書會' })).toBeVisible();
    await expect(
      ming.getByText(`主辦人不開放自行修改或取消報名；要調整請聯絡主辦人（甲-${stamp}）。`),
    ).toBeVisible();
    await expect(ming.getByRole('button', { name: '增加 入場' })).toHaveCount(0);
    await expect(ming.getByRole('button', { name: '減少 入場' })).toHaveCount(0);
    await expect(ming.getByRole('button', { name: '取消報名' })).toHaveCount(0);
    await expect(ming.getByText('×2')).toBeVisible();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'locked', width, height);
    await context.close();
  });
}

async function itemsOf(page: Page, origin: string, eventId: string): Promise<string[]> {
  const res = await rpc(page.request, origin, 'GetEvent', { id: eventId });
  return (res.items as { id: string }[]).map((i) => i.id);
}
