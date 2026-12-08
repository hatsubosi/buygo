import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// End-to-end flow 5 (ticket 15): a plain user cannot open group buys, and a
// suspended person is blocked. The first half is stage 2 (work item 2-13),
// the second half and the dev login for each role work item 1-12. Needs the
// API started with BUYGO_DEV_LOGIN=true and `npm start` running.

type Role = '使用者' | '主辦人' | '系統管理員';

/** Signs in through the dev-login block of /login. */
async function signIn(page: Page, name: string, role: Role): Promise<void> {
  await page.goto('/login');
  await page.getByLabel('名稱').fill(name);
  await page.getByLabel('身分').selectOption({ label: role });
  await page.getByRole('link', { name: '假登入' }).click();
  await expect(page.getByRole('button', { name: `個人選單：${name}` })).toBeVisible();
}

async function signOut(page: Page, name: string): Promise<void> {
  await page.getByRole('button', { name: `個人選單：${name}` }).click();
  await page.getByRole('menuitem', { name: '登出' }).click();
  await expect(page.getByRole('link', { name: '登入', exact: true })).toBeVisible();
  await expect(page.getByText('已登出')).toBeVisible();
}

const topNav = (page: Page) => page.getByRole('navigation', { name: '主選單' });

/** A fresh, signed-out browser context (own cookies) at the project's baseURL. */
async function newPage(browser: Browser, baseURL: string | undefined) {
  const context = await browser.newContext({ baseURL, viewport: { width: 1360, height: 900 } });
  return { context, page: await context.newPage() };
}

test('the dev login signs in and out as a user, an organizer and a sysadmin', async ({
  browser,
  baseURL,
}) => {
  const run = Date.now().toString(36);
  const { context, page } = await newPage(browser, baseURL);
  for (const [prefix, role] of [
    ['user', '使用者'],
    ['organizer', '主辦人'],
    ['sysadmin', '系統管理員'],
  ] as const) {
    const name = `${prefix}-${run}`;
    await signIn(page, name, role);
    await signOut(page, name);
  }
  await context.close();
});

/** Calls an RPC as the page's signed-in user; returns the HTTP status and body. */
async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  return { status: res.status(), body: await res.json() };
}

const SETTINGS = {
  title: '流程 5 測試團購',
  sourceCurrency: 'JPY',
  exchangeRate: '0.22',
  payment: { cashEnabled: true },
  pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
};

test('flow 5 (first half): a plain user cannot open a group buy', async ({ browser, baseURL }) => {
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = Date.now().toString(36);

  // A user who manages nothing: no 我經營的, /manage/g/new sends them home,
  // and the API refuses CreateGroupBuy.
  const plain = await newPage(browser, baseURL);
  await signIn(plain.page, `plain5-${run}`, '使用者');
  await expect(topNav(plain.page).getByRole('link', { name: '我經營的' })).toHaveCount(0);
  await plain.page.goto('/manage/g/new');
  await expect(plain.page).toHaveURL(/\/$/);
  const refused = await rpc(plain.page.request, origin, 'GroupBuyService/CreateGroupBuy', {
    settings: SETTINGS,
  });
  expect(refused.status).toBe(403);
  expect(refused.body.code).toBe('permission_denied');

  // A plain user who manages someone else's group buy sees 我經營的, but
  // still no 開新團購, and /manage/g/new sends them back to /manage.
  const organizer = await newPage(browser, baseURL);
  await signIn(organizer.page, `organizer5-${run}`, '主辦人');
  const created = await rpc(organizer.page.request, origin, 'GroupBuyService/CreateGroupBuy', {
    settings: SETTINGS,
  });
  expect(created.status).toBe(200);
  const invite = await rpc(organizer.page.request, origin, 'GroupBuyService/CreateManagerInvite', {
    groupBuyId: created.body.groupBuy.id,
  });
  expect(invite.status).toBe(200);
  await organizer.context.close();

  const accepted = await rpc(plain.page.request, origin, 'UserService/AcceptManagerInvite', {
    token: invite.body.token,
  });
  expect(accepted.status).toBe(200);
  await plain.page.goto('/manage');
  await expect(plain.page.getByText(SETTINGS.title)).toBeVisible();
  await expect(plain.page.getByRole('link', { name: '開新團購' })).toHaveCount(0);
  await plain.page.goto('/manage/g/new');
  await expect(plain.page).toHaveURL(/\/manage$/);
  expect(
    (
      await rpc(plain.page.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: SETTINGS,
      })
    ).status,
  ).toBe(403);
  await plain.context.close();
});

test('flow 5 (second half): a suspended user is blocked and told why', async ({
  browser,
  baseURL,
}) => {
  const run = Date.now().toString(36);
  const userName = `plain-${run}`;
  const adminName = `admin-${run}`;

  // A plain user: no 我經營的, no 系統管理 (the stage 1-12 completion condition).
  const plain = await newPage(browser, baseURL);
  await signIn(plain.page, userName, '使用者');
  await expect(topNav(plain.page).getByRole('link', { name: '我的訂單' })).toBeVisible();
  await expect(topNav(plain.page).getByRole('link', { name: '我經營的' })).toHaveCount(0);
  await expect(topNav(plain.page).getByRole('link', { name: '系統管理' })).toHaveCount(0);
  await plain.page.setViewportSize({ width: 390, height: 844 });
  const bottom = plain.page.getByRole('navigation', { name: '主要導覽' });
  await expect(bottom.getByRole('link')).toHaveText(['首頁', '我的訂單', '個人']);
  await plain.page.setViewportSize({ width: 1360, height: 900 });
  // The route guards also keep them out: refused signed-in users go home, no error page.
  await plain.page.goto('/manage');
  await expect(plain.page).toHaveURL(/\/$/);
  await plain.page.goto('/admin/users');
  await expect(plain.page).toHaveURL(/\/$/);

  // A sysadmin: sees 我經營的 and 系統管理; /admin goes to /admin/users.
  const admin = await newPage(browser, baseURL);
  const { page } = admin;
  await signIn(page, adminName, '系統管理員');
  await expect(topNav(page).getByRole('link', { name: '我經營的' })).toBeVisible();
  await topNav(page).getByRole('link', { name: '系統管理' }).click();
  await expect(page).toHaveURL(/\/admin\/users$/);
  await page.goto('/admin');
  await expect(page).toHaveURL(/\/admin\/users$/);

  // The users page: find the plain user.
  await expect(page.getByRole('heading', { name: '系統管理', level: 1 })).toBeVisible();
  await page.getByLabel('搜尋使用者').fill(userName);
  const row = page.getByTestId(`user-${userName}`);
  await expect(row).toBeVisible();
  await expect(page.getByTestId(/^user-/)).toHaveCount(1);
  await expect(row).toContainText('正常');

  // Screenshots and AXE, phone then desktop.
  for (const [width, height] of [
    [390, 844],
    [1360, 900],
  ]) {
    await page.setViewportSize({ width, height });
    await expect(row).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, 0));
    const full = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(height, full) });
    await page.screenshot({ path: `e2e/screenshots/1-12-admin-users-${width}.png` });
    await page.setViewportSize({ width, height });
    expect(await seriousViolations(page)).toEqual([]);
  }

  // Cancelling the confirm dialog changes nothing; confirming suspends.
  await row.getByRole('button', { name: `停權：${userName}` }).click();
  await expect(page.getByRole('dialog')).toContainText(`停權「${userName}」？`);
  await page.getByRole('button', { name: '取消' }).click();
  await expect(row).toContainText('正常');
  await row.getByRole('button', { name: `停權：${userName}` }).click();
  await page.getByRole('dialog').getByRole('button', { name: '停權', exact: true }).click();
  await expect(row).toContainText('已停權');

  // The suspended user does something in the app: the request is refused and
  // they are sent to /login (their sessions ended with the suspension, so the
  // request runs as a guest and a signed-in-only RPC refuses it). Saving the
  // profile calls UpdateMe. (Until work item 2-0 this clicked 我的訂單, whose
  // GetMyOrders was removed; that page is a placeholder until stage 3.)
  await plain.page.getByRole('button', { name: `個人選單：${userName}` }).click();
  await plain.page.getByRole('menuitem', { name: '個人' }).click();
  await plain.page.getByRole('button', { name: '儲存' }).click();
  await expect(plain.page).toHaveURL(/\/login/);

  // Signing in again is refused with the explanation, which stays on the page.
  await plain.page.goto(`/auth/dev/login?name=${encodeURIComponent(userName)}&role=user`);
  await expect(plain.page).toHaveURL(/\/login/);
  await expect(plain.page.locator('ui-alert')).toContainText('這位使用者已被停權，無法登入');

  // Restoring lets them in again.
  await row.getByRole('button', { name: `解除停權：${userName}` }).click();
  await page.getByRole('dialog').getByRole('button', { name: '解除停權', exact: true }).click();
  await expect(row).toContainText('正常');
  await signIn(plain.page, userName, '使用者');

  await plain.context.close();
  await admin.context.close();
});
