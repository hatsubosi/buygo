import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// End-to-end flow 9: VIP 匯率 (VP-07, VP-08). The creator sets a VIP rate and
// adds a member by user ID on the settings page; that member reads VIP 價 and
// orders at it; another member reads the normal price and nothing about VIPs;
// a manager reads the list and can edit none of it; the creator stars the VIP
// and the next group buy they open lists them (VP-12). Needs the API started with
// APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start` running.

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

/** Signs in through the dev-login block of /login. */
async function signIn(page: Page, name: string, role: '使用者' | '主辦人'): Promise<void> {
  await page.goto('/login');
  await page.getByLabel('名稱').fill(name);
  await page.getByLabel('身分').selectOption({ label: role });
  await page.getByRole('link', { name: '假登入' }).click();
  await expect(page).not.toHaveURL(/\/login/);
}

const answered = (page: Page, method: string) =>
  page.waitForResponse((r) => r.url().endsWith(`/${method}`) && r.ok());

test('flow 9: a VIP rate, a VIP, another member and a manager', async ({ browser, baseURL }) => {
  test.setTimeout(180_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = Date.now().toString(36);
  const open = async (name: string, role: '使用者' | '主辦人') => {
    const context = await browser.newContext({ baseURL, viewport: { width: 1360, height: 900 } });
    const page = await context.newPage();
    await signIn(page, `${name}-${run}`, role);
    const { me } = await rpc(page.request, origin, 'UserService/GetMe', {});
    return { context, page, id: me.id as string };
  };
  const creator = await open('organizer1', '主辦人');
  const vip = await open('vip', '使用者');
  const other = await open('member', '使用者');
  const manager = await open('manager', '使用者');

  const id = (
    await rpc(creator.page.request, origin, 'GroupBuyService/CreateGroupBuy', {
      settings: {
        title: `流程 9 團購 ${run}`,
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 0 },
        paymentTiming: 'PAYMENT_TIMING_AT_DELIVERY',
        payment: { cashEnabled: true },
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
      },
    })
  ).groupBuy.id as string;
  // 1490 yen: NT$320, and NT$298 for a VIP at 0.2.
  await rpc(creator.page.request, origin, 'GroupBuyService/AddProduct', {
    groupBuyId: id,
    product: { name: '白色戀人', priceOriginal: '1490' },
  });
  await rpc(creator.page.request, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
    id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });
  const invite = await rpc(creator.page.request, origin, 'GroupBuyService/CreateManagerInvite', {
    groupBuyId: id,
  });
  await rpc(manager.page.request, origin, 'UserService/AcceptManagerInvite', {
    token: invite.token,
  });

  // The creator sets the VIP rate and adds the member.
  const settings = creator.page;
  await settings.goto(`/manage/g/${id}/settings`);
  await settings.locator('#vip summary').click();
  await settings.getByTestId('vip-rate').fill('0.2');
  const rated = answered(settings, 'SetGroupBuyVipRate');
  await settings.getByRole('button', { name: '儲存 VIP 匯率' }).click();
  await rated;
  await settings.getByTestId('vip-user-id').fill(vip.id);
  const added = answered(settings, 'AddGroupBuyVip');
  await settings.getByRole('button', { name: '加入', exact: true }).click();
  await added;
  await expect(settings.getByTestId('vip-row')).toContainText(`vip-${run}`);
  expect(await seriousViolations(settings)).toEqual([]);

  // The VIP reads their own price and rate, and orders at it.
  await vip.page.goto(`/g/${id}`);
  await expect(vip.page.getByText('VIP 價 NT$298')).toBeVisible();
  await expect(vip.page.getByTestId('facts')).toContainText('VIP 匯率');
  expect(await seriousViolations(vip.page)).toEqual([]);
  await vip.page.getByRole('button', { name: '增加 白色戀人' }).click();
  await vip.page
    .getByRole('button', { name: '下一步：取貨與聯絡' })
    .filter({ visible: true })
    .click();
  await vip.page.getByRole('radio', { name: /自取/ }).check();
  await vip.page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await vip.page.getByLabel('ID', { exact: true }).fill('vip');
  await vip.page.getByRole('button', { name: '下一步：確認送出' }).click();
  await expect(vip.page).toHaveURL(new RegExp(`/g/${id}/confirm$`));
  const saved = answered(vip.page, 'SaveMyOrder');
  await vip.page.getByRole('button', { name: '送出訂單' }).click();
  await saved;
  // The page talks binary protobuf, so the stored order is read back as JSON.
  const { order } = await rpc(vip.page.request, origin, 'GroupBuyService/GetMyGroupBuyOrder', {
    groupBuyId: id,
  });
  expect(order.items[0].unitPrice).toBe('298');

  // Another member reads the normal price and no VIP wording.
  await other.page.goto(`/g/${id}`);
  await expect(other.page.getByTestId('facts')).toContainText('NT$0.215');
  await expect(other.page.getByText('NT$320').first()).toBeVisible();
  await expect(other.page.getByText('VIP')).toHaveCount(0);

  // A manager reads the rate and the list, and can edit neither.
  await manager.page.goto(`/manage/g/${id}/settings`);
  await manager.page.locator('#vip summary').click();
  await expect(manager.page.getByTestId('vip-rate-text')).toContainText('0.2');
  const row = manager.page.getByTestId('vip-row');
  await expect(row).toContainText(`vip-${run}`);
  await expect(row.getByRole('button')).toHaveCount(0);
  await expect(manager.page.getByTestId('vip-rate')).toHaveCount(0);
  await expect(manager.page.getByTestId('vip-user-id')).toHaveCount(0);

  // A starred VIP is on every group buy the creator opens afterwards (VP-12).
  await settings.goto(`/manage/g/${id}/settings`);
  await settings.locator('#vip summary').click();
  const starred = answered(settings, 'AddFavoriteVip');
  await settings.getByRole('button', { name: `把 vip-${run} 記進常用 VIP` }).click();
  await starred;
  await settings.goto('/manage/g/new');
  await settings.locator('#vip summary').click();
  await expect(settings.getByTestId('new-vips-hint')).toContainText('常用 VIP（1 位）');
  await settings.getByLabel('標題').fill(`流程 9 第二團 ${run}`);
  await settings.getByLabel('報價匯率').fill('0.215');
  const created = answered(settings, 'CreateGroupBuy');
  await settings.getByRole('button', { name: '建立團購' }).click();
  await created;
  await expect(settings).toHaveURL(/\/manage\/g\/[0-9a-f-]+\/settings$/);
  await settings.locator('#vip summary').click();
  await expect(settings.getByTestId('vip-row')).toContainText(`vip-${run}`);

  for (const who of [creator, vip, other, manager]) await who.context.close();
});
