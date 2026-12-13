import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 6-4: the sysadmin's user page, /admin/users, the full version.
// At 390 and 1360 width, with three users made through /auth/dev/login under
// stamped names (a sysadmin, an organizer who makes a group buy through the RPC,
// a plain member):
//   the table's texts (登入方式, 加入日期, 經營中, 角色, 狀態) for each of them; search
//   narrows the list by name; the role filter; suspend the member through the
//   dialog (取消 first) -> 已停權, found with the 已停權 filter, and the member's
//   session no longer works; restore it from that filter -> the row is gone,
//   清除篩選 resets the three filters; change a role through the dialog (取消
//   first) and back, the second time under a role filter the row then leaves;
//   the sysadmin's own row has both controls disabled. axe on the page and on
//   the dialog. Other users exist: the script only looks at its own, found by
//   the stamp, and restores its member also when it fails.
// Screenshots go to e2e/screenshots/6-4-*.png.
// Needs APP_ENV=development and BUYGO_DEV_LOGIN=true.

const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;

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

/** 2026/12/12 in Taipei time. */
function taipeiToday(): string {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      timeZone: 'Asia/Taipei',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    })
      .formatToParts(new Date())
      .map((x) => [x.type, x.value]),
  );
  return `${p['year']}/${p['month']}/${p['day']}`;
}

async function noSideScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

/** Makes sure no user of this run stays suspended (the page may have failed halfway). */
async function restoreMine(request: APIRequestContext, origin: string, stamp: string) {
  const res = await rpc(request, origin, 'UserService/ListUsers', {
    page: { limit: 50 },
    query: stamp,
    suspendedOnly: true,
  });
  for (const u of (res.users ?? []) as { id: string }[]) {
    await rpc(request, origin, 'UserService/SetUserSuspended', { userId: u.id, suspended: false });
  }
}

test('6-4 user management', async ({ page, browser, baseURL }) => {
  test.setTimeout(300_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = `${Date.now()}`;
  const admin = `管理員-${run}`;
  await signIn(page, admin, 'sysadmin');

  const organizerContext = await browser.newContext({ baseURL });
  const organizerPage = await organizerContext.newPage();
  const memberContext = await browser.newContext({ baseURL });
  const memberPage = await memberContext.newPage();

  try {
    for (const [width, height] of WIDTHS) {
      const phone = width < 768;
      const stamp = `6-4-${run}-${width}`;
      const sysadmin = `${stamp}-管理員`;
      const organizer = `${stamp}-主辦人`;
      const member = `${stamp}-成員`;
      const shot = (name: string, target: Page | Locator = page) =>
        target.screenshot({ path: `e2e/screenshots/6-4-${name}-${width}.png` });

      await page.setViewportSize({ width, height });
      await organizerPage.setViewportSize({ width, height });
      await memberPage.setViewportSize({ width, height });

      // ---- the three users
      await signIn(page, sysadmin, 'sysadmin');
      await signIn(organizerPage, organizer, 'organizer');
      await rpc(organizerPage.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title: `${stamp} 團購`,
          sourceCurrency: 'JPY',
          exchangeRate: '0.22',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      });
      await signIn(memberPage, member, 'user');

      const row = (name: string) => page.getByTestId(`user-${name}`);
      const cell = (name: string, label: string) => row(name).locator(`td[data-label="${label}"]`);
      const roleSelect = (name: string) => page.getByRole('combobox', { name: `${name}的角色` });
      const opener = (name: string) => row(name).getByRole('button', { name: `管理${name}` });
      // On a phone the row shows name, role and state; the rest is in its sheet.
      const factOf = async (name: string, label: string) => {
        if (!phone) return (await cell(name, label).innerText()).trim();
        await opener(name).click();
        const fact = dialog.locator('dl > div', { hasText: label }).locator('dd');
        const text = (await fact.innerText()).trim();
        await dialog.getByRole('button', { name: '關閉' }).click();
        await expect(dialog).toHaveCount(0);
        return text;
      };
      const roleOf = (name: string) =>
        phone
          ? row(name).locator('.role-name').innerText()
          : roleSelect(name).evaluate((s: HTMLSelectElement) => s.selectedOptions[0].text.trim());
      const pickRole = async (name: string, label: string) => {
        if (!phone) {
          await roleSelect(name).selectOption({ label });
          return;
        }
        await opener(name).click();
        await dialog.getByTestId('sheet-role').selectOption({ label });
        await dialog.getByRole('button', { name: '變更角色' }).click();
      };
      /** Presses 停權 or 解除停權: in the row, or in the sheet the row opens. */
      const pressSuspend = async (name: string, action: '停權' | '解除停權') => {
        if (!phone) {
          await row(name)
            .getByRole('button', { name: `${action}：${name}` })
            .click();
          return;
        }
        await opener(name).click();
        await dialog.getByRole('button', { name: action, exact: true }).click();
      };
      const search = page.getByRole('searchbox', { name: '搜尋使用者' });
      const roleFilter = page.getByRole('combobox', { name: '依角色篩選' });
      const statusFilter = page.getByRole('combobox', { name: '依狀態篩選' });
      const dialog = page.getByRole('dialog');

      // ---- the page, its filters and the table's columns
      await page.goto('/admin/users');
      await expect(page.getByRole('heading', { level: 1, name: '系統管理' })).toBeVisible();
      await expect(search).toHaveAttribute('placeholder', '搜尋顯示名稱或 Email');
      await expect(roleFilter.getByRole('option')).toHaveText([
        '所有角色',
        '使用者',
        '主辦人',
        '系統管理員',
      ]);
      await expect(statusFilter.getByRole('option')).toHaveText(['所有狀態', '已停權']);
      await expect(page.getByTestId(/^user-/).first()).toBeVisible();
      if (!phone) {
        await expect(page.getByRole('columnheader')).toHaveText([
          '使用者',
          '登入方式',
          '加入日期',
          '經營中',
          '角色',
          '狀態',
          '動作',
        ]);
      }
      await noSideScroll(page);

      // ---- search narrows the list by name
      await search.fill(stamp);
      await expect(page.getByTestId(/^user-/)).toHaveCount(3);
      await expect(page.getByText('顯示 3 位，共 3 位')).toBeVisible();
      await noSideScroll(page);

      const today = [taipeiToday()];
      for (const name of [sysadmin, organizer, member]) {
        expect(await factOf(name, '登入方式')).toBe('假登入');
        await expect(cell(name, '狀態')).toHaveText('正常');
      }
      // The day may turn while the script runs.
      today.push(taipeiToday());
      for (const name of [sysadmin, organizer, member]) {
        expect(today).toContain(await factOf(name, '加入日期'));
      }
      expect(await factOf(organizer, '經營中')).toBe('創建 團購 1 · 活動 0');
      expect(await factOf(member, '經營中')).toBe('—');
      expect(await roleOf(sysadmin)).toBe('系統管理員');
      expect(await roleOf(organizer)).toBe('主辦人');
      expect(await roleOf(member)).toBe('使用者');
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({ path: `e2e/screenshots/6-4-list-${width}.png`, fullPage: true });

      // ---- the sysadmin's own row cannot be changed
      if (phone) {
        await opener(sysadmin).click();
        await expect(dialog.getByTestId('sheet-role')).toBeDisabled();
        await expect(dialog.getByRole('button', { name: '停權', exact: true })).toBeDisabled();
        await dialog.getByRole('button', { name: '關閉' }).click();
        await opener(organizer).click();
        await expect(dialog.getByTestId('sheet-role')).toBeEnabled();
        expect(await seriousViolations(page)).toEqual([]);
        await shot('sheet');
        await dialog.getByRole('button', { name: '關閉' }).click();
        await expect(dialog).toHaveCount(0);
      } else {
        await expect(roleSelect(sysadmin)).toBeDisabled();
        await expect(
          row(sysadmin).getByRole('button', { name: `停權：${sysadmin}` }),
        ).toBeDisabled();
        await expect(roleSelect(organizer)).toBeEnabled();
      }

      // ---- role filter
      await roleFilter.selectOption({ label: '主辦人' });
      await expect(page.getByTestId(/^user-/)).toHaveCount(1);
      await expect(row(organizer)).toBeVisible();
      await roleFilter.selectOption({ label: '所有角色' });
      await expect(page.getByTestId(/^user-/)).toHaveCount(3);

      // ---- search for the member alone
      await search.fill(member);
      await expect(page.getByTestId(/^user-/)).toHaveCount(1);

      // ---- suspend: 取消 changes nothing, 停權 does
      await pressSuspend(member, '停權');
      await expect(dialog).toContainText(`停權「${member}」？`);
      expect(await seriousViolations(page)).toEqual([]);
      await shot('dialog-suspend');
      await dialog.getByRole('button', { name: '取消' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(cell(member, '狀態')).toHaveText('正常');
      await pressSuspend(member, '停權');
      await expect(dialog).toContainText(`停權「${member}」？`);
      await dialog.getByRole('button', { name: '停權', exact: true }).click();
      await expect(dialog).toHaveCount(0);
      await expect(cell(member, '狀態')).toHaveText('已停權');
      if (!phone) {
        await expect(
          row(member).getByRole('button', { name: `解除停權：${member}` }),
        ).toBeVisible();
      }

      // The member's session ended with it.
      await memberPage.goto('/me');
      await expect(memberPage).toHaveURL(/\/login/);

      // ---- found with the 已停權 filter, which 載入更多 and the search keep
      await search.fill(stamp);
      await statusFilter.selectOption({ label: '已停權' });
      await expect(page.getByTestId(/^user-/)).toHaveCount(1);
      await expect(row(member)).toBeVisible();
      await expect(page.getByText('顯示 1 位，共 1 位')).toBeVisible();
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({ path: `e2e/screenshots/6-4-suspended-${width}.png`, fullPage: true });

      // ---- restore it from that filter: the row leaves the list
      await pressSuspend(member, '解除停權');
      await expect(dialog).toContainText(`解除「${member}」的停權？`);
      await dialog.getByRole('button', { name: '解除停權', exact: true }).click();
      await expect(dialog).toHaveCount(0);
      await expect(page.getByTestId(/^user-/)).toHaveCount(0);
      await expect(page.getByText('沒有符合條件的使用者')).toBeVisible();
      await expect(page.getByText('顯示 0 位')).toHaveCount(0);
      expect(await seriousViolations(page)).toEqual([]);
      await shot('empty');

      // ---- 清除篩選 resets the search and both filters
      await roleFilter.selectOption({ label: '使用者' });
      await page.getByRole('button', { name: '清除篩選' }).click();
      await expect(search).toHaveValue('');
      await expect(roleFilter).toHaveValue('0');
      await expect(statusFilter).toHaveValue('');
      await expect(page.getByTestId(/^user-/).first()).toBeVisible();
      expect(await page.getByTestId(/^user-/).count()).toBeGreaterThan(0);

      // The member can sign in again.
      await signIn(memberPage, member, 'user');

      // ---- change a role through the dialog, and back
      await search.fill(stamp);
      await expect(page.getByTestId(/^user-/)).toHaveCount(3);
      await pickRole(member, '主辦人');
      await expect(dialog).toContainText(`把「${member}」改為主辦人？`);
      expect(await seriousViolations(page)).toEqual([]);
      await dialog.getByRole('button', { name: '取消' }).click();
      await expect(dialog).toHaveCount(0);
      expect(await roleOf(member)).toBe('使用者');
      await pickRole(member, '主辦人');
      await dialog.getByRole('button', { name: '改為主辦人' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(page.getByTestId(/^user-/)).toHaveCount(3);
      expect(await roleOf(member)).toBe('主辦人');

      // Back to 使用者 under the role filter 主辦人: the row leaves, the count follows.
      await roleFilter.selectOption({ label: '主辦人' });
      await expect(page.getByTestId(/^user-/)).toHaveCount(2);
      await expect(page.getByText('顯示 2 位，共 2 位')).toBeVisible();
      await pickRole(member, '使用者');
      await dialog.getByRole('button', { name: '改為使用者' }).click();
      await expect(dialog).toHaveCount(0);
      await expect(page.getByTestId(/^user-/)).toHaveCount(1);
      await expect(row(member)).toHaveCount(0);
      await expect(page.getByText('顯示 1 位，共 1 位')).toBeVisible();
      await roleFilter.selectOption({ label: '使用者' });
      await expect(row(member)).toBeVisible();
      expect(await roleOf(member)).toBe('使用者');
      await noSideScroll(page);
      await restoreMine(page.request, origin, stamp);
    }
  } finally {
    await restoreMine(page.request, origin, `6-4-${run}`);
    await organizerContext.close();
    await memberContext.close();
  }
});
