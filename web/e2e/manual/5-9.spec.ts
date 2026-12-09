import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 5-9: the registration list, payments and attendance. An organizer
// (甲, dev login) opens 12/20 桌遊聚會 with 入場, 午餐便當 and 紀念骰子;
// 小明, 小芸 and 阿華 register, 小明 and 阿華 report a transfer each. On
// /manage/e/:id/registrations the 午餐便當 chip lists only 小明; 全部到齊 on
// 小芸 raises the head's 入場 已到, and under 還沒到齊 小芸 is gone. On the 付款
// tab confirming 小明's transfer takes the tab's count from 2 to 1. 替別人報名
// registers 小新, who had none; 小芸's /e/:id shows 已到 1. Screenshots at
// 1360 and 390 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const service = path.includes('/') ? path : `EventService/${path}`;
  const res = await request.post(`/api/buygo.v1.${service}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string, role: string, redirect = '/') {
  const query = new URLSearchParams({ name, role, redirect });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(new RegExp(`${redirect.replace(/\//g, '\\/')}$`));
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/5-9-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

/** A member in their own browser context, signed in. */
async function member(browser: Browser, baseURL: string | undefined, name: string) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  return { context, page };
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`5-9 registrations and payments at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(180_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;

    await signIn(page, `甲-${stamp}`, 'organizer');
    const start = Date.now() + 30 * DAY;
    const created = await rpc(page.request, origin, 'CreateEvent', {
      settings: {
        title: '12/20 桌遊聚會',
        startTime: new Date(start).toISOString(),
        endTime: new Date(start + 5 * 60 * 60 * 1000).toISOString(),
        location: '台北市中山區 骰子工坊',
        registrationDeadline: new Date(Date.now() + 28 * DAY).toISOString(),
        allowModification: true,
        payment: { cashEnabled: true, transferEnabled: true, transferInstructions: '玉山銀行' },
      },
      items: [
        { name: '入場', price: 300, maxParticipants: 24, minParticipants: 10, allowMultiple: true },
        { name: '午餐便當', price: 150, allowMultiple: true },
        { name: '紀念骰子', price: 80, minParticipants: 8, maxParticipants: 10 },
      ],
      discounts: [{ minDistinctItems: 2, discountAmount: 50 }],
    });
    const id = created.event.id as string;
    await rpc(page.request, origin, 'UpdateEventStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
    const items = (await rpc(page.request, origin, 'GetEvent', { id })).items as {
      id: string;
      name: string;
    }[];
    const item = (name: string) => items.find((i) => i.name === name)?.id as string;

    const register = async (name: string, seats: [string, number][], report?: string) => {
      const m = await member(browser, baseURL, `${name}-${stamp}`);
      const saved = await rpc(m.page.request, origin, 'SaveMyRegistration', {
        eventId: id,
        items: seats.map(([n, quantity]) => ({ eventItemId: item(n), quantity })),
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: `${name}_line` },
      });
      if (report) {
        await rpc(m.page.request, origin, 'AddMyRegistrationPayment', {
          registrationId: saved.registration.id,
          payment: {
            method: 'PAYMENT_METHOD_TRANSFER',
            accountLast5: report,
            amount: '300',
            paidAt: new Date(Date.now() - 3_600_000).toISOString(),
          },
        });
      }
      return m;
    };
    const ming = await register(
      '小明',
      [
        ['入場', 2],
        ['午餐便當', 1],
      ],
      '12345',
    );
    const yun = await register('小芸', [['入場', 1]]);
    const hua = await register('阿華', [['紀念骰子', 1]], '54321');
    const xin = await member(browser, baseURL, `小新-${stamp}`);
    const xinId = (await rpc(xin.page.request, origin, 'UserService/GetMe', {})).me.id as string;

    await page.setViewportSize({ width, height });
    await page.goto(`/manage/e/${id}`);
    await expect(page).toHaveURL(new RegExp(`/manage/e/${id}/registrations$`));
    const rows = page.getByTestId('registrations-table').locator('tbody tr');
    await expect(rows).toHaveCount(3);
    const payTab = page.getByRole('navigation', { name: '活動管理' }).getByRole('link', {
      name: /付款/,
    });
    await expect(payTab).toContainText('2 待確認');

    // The item chip lists only the people with that item.
    const chips = page.getByRole('group', { name: '篩選報名' });
    await chips.getByRole('button', { name: /^午餐便當/ }).click();
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText(`小明-${stamp}`);
    await expect(page.getByTestId('item-totals').locator('.total')).toHaveCount(1);

    // 全部到齊 raises the head's 已到; under 還沒到齊 that row is gone.
    await chips.getByRole('button', { name: /^全部/ }).click();
    await expect(rows).toHaveCount(3);
    const entryArrived = page.locator(
      `.total[data-item="${item('入場')}"] [data-testid="attended"]`,
    );
    await expect(entryArrived).toHaveText('0');
    await page.getByRole('button', { name: `小芸-${stamp} 全部到齊` }).click();
    await expect(entryArrived).toHaveText('1');
    const yunRow = rows.filter({ hasText: `小芸-${stamp}` });
    await expect(yunRow.getByText('已到齊')).toBeVisible();
    await expect(page.getByRole('button', { name: `移除報名 小芸-${stamp}` })).toBeDisabled();
    await page.getByRole('button', { name: `小明-${stamp} 入場 已到加一` }).click();
    await expect(
      page.getByRole('button', { name: `小明-${stamp} 入場 ×2，已到 1 / 2` }),
    ).toBeVisible();
    await chips.getByRole('button', { name: /^還沒到齊/ }).click();
    await expect(rows).toHaveCount(2);
    await expect(rows.filter({ hasText: `小芸-${stamp}` })).toHaveCount(0);
    await chips.getByRole('button', { name: /^全部/ }).click();
    await expect(rows).toHaveCount(3);
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'registrations', width, height);

    // 付款: confirming one pending transfer takes the tab's count down by one.
    await payTab.click();
    await expect(page).toHaveURL(new RegExp(`/manage/e/${id}/payments$`));
    const cards = page.locator('article.card');
    await expect(cards).toHaveCount(2);
    await shot(page, 'payments', width, height);
    await cards
      .filter({ hasText: `小明-${stamp}` })
      .getByRole('button', { name: /^確認/ })
      .click();
    await expect(payTab).toContainText('1 待確認');
    expect(await seriousViolations(page)).toEqual([]);

    // 替別人報名: 小新 has no registration yet.
    await page.getByRole('link', { name: '報名與出席' }).click();
    await expect(rows).toHaveCount(3);
    await page.getByRole('button', { name: '替別人報名' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('使用者 ID').fill(xinId);
    await dialog.getByRole('button', { name: '查詢名字' }).click();
    await expect(dialog.getByText(`小新-${stamp}`)).toBeVisible();
    await dialog.getByRole('button', { name: '增加 入場' }).click();
    await dialog.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await dialog.getByRole('textbox', { name: 'ID', exact: true }).fill('xin_line');
    await shot(page, 'register-for', width, height);
    await dialog.getByRole('button', { name: '建立報名' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(rows).toHaveCount(4);
    await expect(rows.filter({ hasText: `小新-${stamp}` })).toContainText('LINE · xin_line');

    // 付款紀錄: 阿華's pending transfer is listed.
    await page.getByRole('button', { name: `付款紀錄 阿華-${stamp}` }).click();
    await expect(dialog.getByText('待確認')).toBeVisible();
    await shot(page, 'payment-records', width, height);
    await dialog.getByRole('button', { name: '關閉' }).click();

    // The member sees 已到 1 on their item.
    await yun.page.setViewportSize({ width, height });
    await yun.page.goto(`/e/${id}`);
    const entry = yun.page.getByTestId('event-item').filter({ hasText: '入場' });
    await expect(entry.getByText('已到 1')).toBeVisible();
    await shot(yun.page, 'member', width, height);

    // /manage lists the event with what waits; /orders lists 小明's registration.
    await page.goto('/manage');
    const row = page.getByTestId('event-card').filter({ hasText: '12/20 桌遊聚會' }).first();
    await expect(row).toContainText('4 筆');
    await expect(row).toContainText('1 筆付款待確認');
    await expect(row).toContainText('紀念骰子未達下限');
    await shot(page, 'manage', width, height);
    await ming.page.setViewportSize({ width, height });
    await ming.page.goto('/orders');
    await expect(ming.page.getByTestId('event-cards')).toContainText('12/20 桌遊聚會');
    await shot(ming.page, 'orders', width, height);

    for (const m of [ming, yun, hua, xin]) await m.context.close();
  });
}
