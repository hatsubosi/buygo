import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 2-11: the group-buy settings page. Two dev-login accounts first
// prepare data straight through the RPCs: 甲 (organizer) makes a group buy and
// an invite, 乙 accepts it, and 甲 puts 乙 on the favourite-manager list. Then
// 甲 opens a new group buy ticking 乙, fills the settings (自取 with the note
// 「面交（限雙北）」, kept after a reload) and opens it, saving a screenshot at
// 1360 and 390 width under e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const SETTINGS = {
  sourceCurrency: 'JPY',
  exchangeRate: '0.22',
  payment: { cashEnabled: true },
  pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
};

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

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`2-11 group buy settings at ${width}px`, async ({ page, browser, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });

    // 甲 signs in, makes a group buy and an invite link.
    await signIn(page, `甲-${stamp}`, 'organizer');
    const first = (
      await rpc(page.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: { title: '準備用的團購', ...SETTINGS },
      })
    ).groupBuy.id as string;
    const { token } = await rpc(page.request, origin, 'GroupBuyService/CreateManagerInvite', {
      groupBuyId: first,
    });

    // 乙 accepts it in a separate browser context (its own cookie).
    const otherContext = await browser.newContext({ baseURL });
    const other = await otherContext.newPage();
    const otherName = `乙-${stamp}`;
    await signIn(other, otherName, 'user');
    await rpc(other.request, origin, 'UserService/AcceptManagerInvite', { token });
    const otherId = (await rpc(other.request, origin, 'UserService/GetMe', {})).me.id as string;
    await otherContext.close();

    // 甲 puts 乙 on the favourite-manager list.
    await rpc(page.request, origin, 'UserService/AddFavoriteManager', { userId: otherId });

    // Open a new group buy, ticking 乙.
    await page.goto('/manage/g/new');
    await expect(page.getByRole('heading', { name: '開新團購', level: 1 })).toBeVisible();
    await expect(page.getByText('管理員看得到所有成員的收件資料與付款紀錄')).toBeVisible();
    const tick = page.getByRole('checkbox', { name: otherName });
    await expect(tick).not.toBeChecked();
    await tick.check();
    await page.getByLabel('標題').fill('2026 冬季東京藥妝零食代購');
    await page.getByLabel('報價匯率').fill('0.215');
    await page.getByRole('button', { name: '建立團購' }).click();

    // The settings page lists 乙 as a manager.
    await expect(page).toHaveURL(/\/manage\/g\/[0-9a-f-]+\/settings$/);
    const id = page.url().split('/').at(-2) as string;
    await expect(
      page.getByRole('heading', { name: '2026 冬季東京藥妝零食代購', level: 1 }),
    ).toBeVisible();
    const managerRow = page.getByTestId('manager-row');
    await expect(managerRow).toHaveCount(1);
    await expect(managerRow).toContainText(otherName);
    await expect(managerRow).toContainText('管理員');
    await expect(page.getByTestId('creator-row')).toContainText(`甲-${stamp}（你）`);

    // Fill the settings: 自取 with a note, then save and reload.
    const self = page.getByTestId('pickup-self');
    await self.getByRole('checkbox', { name: '自取' }).check();
    const note = page.getByLabel('自取的備註');
    await expect(note).toHaveAttribute('maxlength', '30');
    await note.fill('面交（限雙北）');
    await expect(self).toContainText('7 / 30');
    await page
      .getByRole('textbox', { name: '說明 （選填）', exact: true })
      .fill('12 月初飛東京，回程行李有空位就幫大家帶。');
    await page.getByRole('checkbox', { name: '轉帳' }).check();
    await page.getByLabel('轉帳說明（成員回報付款時會看到）').fill('玉山銀行（808） 戶名 小安');
    await page.getByRole('button', { name: '儲存' }).click();
    await expect(page.getByText('已儲存')).toBeVisible();
    await page.reload();
    await expect(page.getByLabel('自取的備註')).toHaveValue('面交（限雙北）');
    await expect(
      page.getByTestId('pickup-self').getByRole('checkbox', { name: '自取' }),
    ).toBeChecked();
    await expect(page.getByRole('textbox', { name: '說明 （選填）', exact: true })).toHaveValue(
      '12 月初飛東京，回程行李有空位就幫大家帶。',
    );

    // Opening needs a product (A-1); products get their page in 2-12.
    const status = page.getByRole('group', { name: '狀態' });
    await status.getByRole('button', { name: '開放中' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('heading', { name: '改成開放中？' })).toBeVisible();
    await dialog.getByRole('button', { name: '改成開放中' }).click();
    // The server's reason stays in the dialog.
    await expect(dialog.getByRole('alert')).not.toBeEmpty();
    await dialog.getByRole('button', { name: '取消' }).click();
    await expect(status.getByRole('button', { name: '草稿' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await rpc(page.request, origin, 'GroupBuyService/AddProduct', {
      groupBuyId: id,
      product: { name: '隱形眼鏡', priceOriginal: '1490' },
    });
    await status.getByRole('button', { name: '開放中' }).click();
    await dialog.getByRole('button', { name: '改成開放中' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(status.getByRole('button', { name: '開放中' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(page.locator('app-group-buy-header')).toContainText('開放中');

    // Full-height shot, like 2-10.
    await page.evaluate(() => window.scrollTo(0, 0));
    const full = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(height, full) });
    await page.screenshot({ path: `e2e/screenshots/2-11-settings-${width}.png` });
    await page.setViewportSize({ width, height });
    expect(await seriousViolations(page)).toEqual([]);
  });
}
