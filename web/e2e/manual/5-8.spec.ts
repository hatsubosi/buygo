import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 5-8: the event settings page. Data is prepared as in 2-11: 甲
// (organizer) makes a group buy and an invite through the RPCs, 乙 accepts
// it, and 甲 puts 乙 on the favourite-manager list. Then 甲 opens a new
// event on /manage/e/new ticking 乙, with three items and two discount
// levels; the settings page lists 乙 as a manager and keeps the items and
// levels after a reload. Screenshots at 1360 and 390 width go under
// e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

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

/** Fills the item in row `row` (named 新項目 until its name is typed). */
async function fillItem(
  page: Page,
  row: number,
  item: { name: string; price: string; multiple?: boolean; max?: string; min?: string },
) {
  await page.getByLabel('項目名稱', { exact: true }).nth(row).fill(item.name);
  await page.getByLabel(`${item.name}的價格`).fill(item.price);
  if (item.multiple) await page.getByLabel(`${item.name}允許多名額`).check();
  if (item.max) await page.getByLabel(`${item.name}的上限`).fill(item.max);
  if (item.min) await page.getByLabel(`${item.name}的下限`).fill(item.min);
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`5-8 event settings at ${width}px`, async ({ page, browser, baseURL }) => {
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    await page.setViewportSize({ width, height });

    // 甲 signs in, makes a group buy and an invite link.
    await signIn(page, `甲-${stamp}`, 'organizer');
    const first = (
      await rpc(page.request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title: '準備用的團購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.22',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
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

    // Open a new event, ticking 乙.
    await page.goto('/manage/e/new');
    await expect(page.getByRole('heading', { name: '開新活動', level: 1 })).toBeVisible();
    const tick = page.getByRole('checkbox', { name: otherName });
    await expect(tick).not.toBeChecked();
    await tick.check();
    await page.getByLabel('活動名稱').fill('12/20 桌遊聚會');
    await page
      .getByRole('textbox', { name: '地點 （選填）', exact: true })
      .fill('台北市中山區 · 骰子工坊（B1 包場）');
    await page.getByLabel('開始時間', { exact: true }).fill('2027-12-20T13:00');
    await page.getByLabel('結束時間', { exact: true }).fill('2027-12-20T18:00');
    await page.getByLabel('報名截止時間（選填；時間到自動截止）').fill('2027-12-18T23:59');
    await page.getByRole('checkbox', { name: '轉帳' }).check();
    await page.getByLabel('轉帳說明（成員回報付款時會看到）').fill('國泰世華（013） 戶名 小安');

    await fillItem(page, 0, { name: '入場', price: '300', multiple: true, max: '24', min: '10' });
    await page.getByRole('button', { name: '新增項目' }).click();
    await fillItem(page, 1, { name: '午餐便當', price: '150', multiple: true });
    await page.getByLabel('午餐便當的開始時間').fill('2027-12-20T12:00');
    await page.getByLabel('午餐便當的結束時間').fill('2027-12-20T13:00');
    await page.getByRole('button', { name: '新增項目' }).click();
    await fillItem(page, 2, { name: '紀念骰子', price: '80', max: '10', min: '8' });

    await page.getByRole('button', { name: '新增一級' }).click();
    await page.getByLabel('2 個項目的折扣').fill('50');
    await page.getByRole('button', { name: '新增一級' }).click();
    await page.getByLabel('3 個項目的折扣').fill('120');
    await page.getByRole('button', { name: '建立活動' }).click();

    // The settings page lists 乙 as a manager.
    await expect(page).toHaveURL(/\/manage\/e\/[0-9a-f-]+\/settings$/);
    await expect(page.getByRole('heading', { name: '12/20 桌遊聚會', level: 1 })).toBeVisible();
    await expect(page.getByRole('navigation', { name: '活動管理' })).toContainText('設定');
    const managerRow = page.getByTestId('manager-row');
    await expect(managerRow).toHaveCount(1);
    await expect(managerRow).toContainText(otherName);
    await expect(page.getByTestId('creator-row')).toContainText(`甲-${stamp}（你）`);

    // Items and levels survive a reload.
    await page.reload();
    await expect(page.getByTestId('item-row')).toHaveCount(3);
    await expect(page.getByLabel('入場的上限')).toHaveValue('24');
    await expect(page.getByLabel('入場的下限')).toHaveValue('10');
    await expect(page.getByLabel('入場允許多名額')).toBeChecked();
    await expect(page.getByLabel('紀念骰子允許多名額')).not.toBeChecked();
    await expect(page.getByLabel('午餐便當的開始時間')).toHaveValue('2027-12-20T12:00');
    await expect(page.getByTestId('discount-row')).toHaveCount(2);
    await expect(page.getByLabel('3 個項目的折扣')).toHaveValue('120');
    await expect(page.getByLabel('報名截止時間（選填；時間到自動截止）')).toHaveValue(
      '2027-12-18T23:59',
    );

    // Full-height shot, like 2-11.
    await page.evaluate(() => window.scrollTo(0, 0));
    const full = await page.evaluate(() => document.documentElement.scrollHeight);
    await page.setViewportSize({ width, height: Math.max(height, full) });
    await page.screenshot({ path: `e2e/screenshots/5-8-settings-${width}.png` });
    await page.setViewportSize({ width, height });
    expect(await seriousViolations(page)).toEqual([]);
  });
}
