import { expect, test, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Stage 5 exit condition: one event goes from being created to people
// registering, a payment being confirmed and attendance recorded at the door,
// every step on screen (no RPC calls; the dev login URL is the only shortcut,
// and the check-in link is read off the QR's wrapper in place of a camera), at
// 1360 and at 390 width. 甲 creates and opens the event; 小明 finds it on the
// home page, registers for 入場 and 午餐便當 and reports a transfer; 小芸
// registers for 入場. 甲 confirms 小明's transfer on the 付款 tab, records 小明
// as all arrived on the registration list, then scans 小芸's QR: 全部到齊 and
// 記一筆現場收款 in cash. Screenshots go to e2e/screenshots/stage-5-<step>-<width>.png.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`
// (or E2E_STACK_URL and E2E_DEV_URL set to a compose stack's origin).

async function signIn(page: Page, name: string, role: 'user' | 'organizer'): Promise<void> {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function shot(page: Page, step: string, width: number): Promise<void> {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/stage-5-${step}-${width}.png`, fullPage: true });
}

/** Axe on the page as it stands; the message names the page so a failure is findable. */
async function clean(page: Page): Promise<void> {
  const found = await seriousViolations(page);
  expect(found, `axe on ${page.url()}`).toEqual([]);
}

/** A person in their own browser context at this width, signed in. */
async function person(
  browser: Browser,
  baseURL: string | undefined,
  name: string,
  role: 'user' | 'organizer',
  width: number,
  height: number,
): Promise<Page> {
  const context = await browser.newContext({ baseURL, viewport: { width, height } });
  const page = await context.newPage();
  await signIn(page, name, role);
  return page;
}

/** A member finds the event on the home page and registers through the event page. */
async function register(page: Page, title: string, items: string[], handle: string) {
  await page.goto('/');
  // Phones show one list at a time, 團購 first.
  const events = page.getByRole('group', { name: '列表' }).getByRole('button', { name: /^活動/ });
  await expect(page.getByText(title).first()).toBeAttached();
  if (await events.isVisible()) await events.click();
  await page
    .getByRole('link', { name: new RegExp(title) })
    .first()
    .click();
  await expect(page.getByRole('heading', { name: title, level: 1 })).toBeVisible();
  for (const item of items) {
    // Multi-seat items have a stepper, one-seat items a checkbox.
    const plus = page.getByRole('button', { name: `增加 ${item}` });
    if (await plus.count()) await plus.click();
    else await page.getByRole('checkbox', { name: `報名 ${item}` }).check();
  }
  await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await page.getByLabel('ID').fill(handle);
  await page.getByRole('button', { name: '報名', exact: true }).click();
  await expect(page.getByTestId('registered')).toContainText('你已報名');
  await clean(page);
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`stage 5: an event from creation to check-in at ${width}px`, async ({
    browser,
    baseURL,
  }) => {
    test.setTimeout(240_000);
    const stamp = `${width}-${Date.now()}`;
    const title = `桌遊聚會-${stamp}`;
    const names = { org: `甲-${stamp}`, ming: `小明-${stamp}`, yun: `小芸-${stamp}` };
    const org = await person(browser, baseURL, names.org, 'organizer', width, height);
    const dialog = org.getByRole('dialog');

    // ---- 甲 creates the event on /manage/e/new and opens it ----
    await org.goto('/manage');
    await org.getByRole('link', { name: '開新活動' }).first().click();
    await expect(org.getByRole('heading', { name: '開新活動', level: 1 })).toBeVisible();
    await org.getByLabel('活動名稱').fill(title);
    await org.getByLabel('開始時間', { exact: true }).fill('2027-12-20T13:00');
    await org.getByLabel('結束時間', { exact: true }).fill('2027-12-20T18:00');
    await org.getByRole('checkbox', { name: '現金（現場收款）' }).check();
    await org.getByRole('checkbox', { name: '轉帳' }).check();
    await org.getByLabel('轉帳說明（成員回報付款時會看到）').fill('國泰世華（013） 戶名 小安');
    // The new form starts with one empty item row.
    await org.getByLabel('項目名稱', { exact: true }).nth(0).fill('入場');
    await org.getByLabel('入場的價格').fill('300');
    await org.getByLabel('入場允許多名額').check();
    await org.getByLabel('入場的上限').fill('24');
    await org.getByRole('button', { name: '新增項目' }).click();
    await org.getByLabel('項目名稱', { exact: true }).nth(1).fill('午餐便當');
    await org.getByLabel('午餐便當的價格').fill('150');
    await org.getByRole('button', { name: '新增一級' }).click();
    await org.getByLabel('2 個項目的折扣').fill('50');
    await clean(org);
    await org.getByRole('button', { name: '建立活動' }).click();
    await expect(org.getByRole('heading', { name: title, level: 1 })).toBeVisible();
    const id = /\/manage\/e\/([^/]+)\//.exec(org.url())?.[1] ?? '';
    expect(id).not.toBe('');

    const status = org.getByRole('group', { name: '狀態' });
    await status.getByRole('button', { name: '開放中' }).click();
    await dialog.getByRole('button', { name: '改成開放中' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(status.getByRole('button', { name: '開放中' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await clean(org);
    await shot(org, '1-settings', width);

    // ---- 小明 registers and reports a transfer; 小芸 registers ----
    const ming = await person(browser, baseURL, names.ming, 'user', width, height);
    await register(ming, title, ['入場', '午餐便當'], 'ming_line');
    await expect(ming.getByTestId('registered')).toContainText('應付 NT$400');
    await shot(ming, '2-registered', width);
    await ming.getByRole('link', { name: '回報付款' }).click();
    await ming
      .getByRole('group', { name: '付款方式' })
      .getByRole('button', { name: '轉帳' })
      .click();
    await ming.getByLabel('你的轉帳帳號後五碼').fill('40217');
    await ming.getByLabel('金額（NT$）').fill('400');
    await clean(ming);
    await ming.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(ming.getByTestId('payment').first()).toContainText('待確認');

    const yun = await person(browser, baseURL, names.yun, 'user', width, height);
    await register(yun, title, ['入場'], 'yun_line');

    // ---- 甲 confirms the transfer on the 付款 tab ----
    await org.goto('/manage');
    const card = org.getByTestId('event-card').filter({ hasText: title });
    await expect(card).toContainText('1 筆付款待確認');
    await clean(org);
    await shot(org, '3-manage', width);
    await card.getByRole('link', { name: '進入管理' }).click();
    await expect(org).toHaveURL(new RegExp(`/manage/e/${id}/registrations$`));
    const rows = org.getByTestId('registrations-table').locator('[data-registration]');
    await expect(rows).toHaveCount(2);
    const tabs = org.getByRole('navigation', { name: '活動管理' });
    await expect(tabs.getByRole('link', { name: /付款/ })).toContainText('1 待確認');
    await tabs.getByRole('link', { name: /付款/ }).click();
    await clean(org);
    await shot(org, '4-payments', width);
    await org.getByRole('button', { name: `確認 ${names.ming} 的 NT$400` }).click();
    await expect(tabs.getByRole('link', { name: /付款/ })).not.toContainText('待確認');

    // ---- 甲 records 小明 as all arrived on the registration list ----
    await tabs.getByRole('link', { name: '報名與出席' }).click();
    const mingRow = rows.filter({ hasText: names.ming });
    await expect(mingRow).toContainText('已付清');
    await mingRow.getByRole('button', { name: `${names.ming} 全部到齊` }).click();
    await expect(
      mingRow.getByRole('button', { name: `${names.ming} 入場 ×1，已到` }),
    ).toBeVisible();
    await expect(
      mingRow.getByRole('button', { name: `${names.ming} 午餐便當 ×1，已到` }),
    ).toBeVisible();
    await expect(org.getByTestId('item-totals')).toContainText(/入場\s*1\s*\/ 2 名額/);
    await clean(org);
    await shot(org, '5-registrations', width);

    // ---- 甲 scans 小芸's QR: 全部到齊 and cash at the door ----
    await yun.getByTestId('registered').getByRole('button', { name: '報到 QR' }).click();
    const qr = yun.getByTestId('checkin-qr');
    // The dialog's element can be attached a moment before its bindings run.
    await expect(qr).toHaveAttribute('data-checkin-url', /\/checkin\/./);
    const url = (await qr.getAttribute('data-checkin-url')) ?? '';
    await clean(yun);
    await shot(yun, '6-qr', width);

    await org.goto(new URL(url).pathname);
    await expect(org.getByRole('heading', { name: names.yun, level: 1 })).toBeVisible();
    await org.getByRole('button', { name: `${names.yun} 全部到齊` }).click();
    await expect(org.getByTestId('last-recorded')).toContainText(`· ${names.org}`);
    await org.getByRole('button', { name: '記一筆現場收款' }).click();
    await dialog.getByTestId('pay-method').selectOption({ label: '現金' });
    await dialog.getByTestId('pay-amount').fill('300');
    await dialog.getByRole('button', { name: '記下收款' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(org.getByTestId('checkin-pay')).toContainText('已付清');
    await expect(org.getByRole('button', { name: '記一筆現場收款' })).toHaveCount(0);
    await clean(org);
    await shot(org, '7-checkin', width);

    // ---- Back on the list: everybody arrived and paid ----
    await org.getByRole('link', { name: '回報名名單' }).click();
    await expect(org.getByTestId('item-totals')).toContainText(/入場\s*2\s*\/ 2 名額/);
    await org
      .getByRole('group', { name: '篩選報名' })
      .getByRole('button', { name: /^還沒到齊/ })
      .click();
    await expect(rows).toHaveCount(0);
    await org
      .getByRole('group', { name: '篩選報名' })
      .getByRole('button', { name: /^未付清/ })
      .click();
    await expect(rows).toHaveCount(0);

    // ---- The members see it on their own pages ----
    await ming.goto('/orders');
    const mine = ming.getByTestId('event-cards').locator('li', { hasText: title });
    await expect(mine).toContainText('已付清');
    await clean(ming);
    await shot(ming, '8-orders', width);
    await yun.goto(`/e/${id}`);
    await expect(yun.getByTestId('registered')).toContainText('已付清');
    await expect(yun.getByText('已到 1')).toBeVisible();
    await clean(yun);

    await Promise.all([ming, yun, org].map((p) => p.context().close()));
  });
}
