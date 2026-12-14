import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-6b: a user deletes themselves at /me/delete, at 390 and 1360.
// An organizer with an open group buy, who also ordered in it, finds both in
// the way; the links lead there. Once the order is gone and the group buy
// archived they type their name, are signed out on the home page, the old
// session is over, and the same login makes a new user without the old group
// buy. Axe on both states; screenshots go to e2e/screenshots/7-6b/.
// Needs APP_ENV=development and BUYGO_DEV_LOGIN=true. RPCs only set up and
// read back; everything made carries a stamp.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string) {
  const query = new URLSearchParams({ name, role: 'organizer', redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function shoot(page: Page, name: string, width: number) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
  expect(await seriousViolations(page)).toEqual([]);
  await page.screenshot({ path: `e2e/screenshots/7-6b/${name}-${width}.png`, fullPage: true });
}

for (const width of [390, 1360]) {
  test(`a user deletes themselves at ${width}px`, async ({ page, baseURL }) => {
    await page.setViewportSize({ width, height: 844 });
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const name = `小刪 ${stamp}`;
    const title = `要封存的團購 ${stamp}`;
    await signIn(page, name);
    const request = page.request;
    const oldId = (await rpc(request, origin, 'UserService/GetMe', {})).me.id as string;
    const id = (
      await rpc(request, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title,
          deadline: new Date(Date.now() + 15 * DAY).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      })
    ).groupBuy.id as string;
    const product = (
      await rpc(request, origin, 'GroupBuyService/AddProduct', {
        groupBuyId: id,
        product: { name: '白色戀人', priceOriginal: '1490', specs: [{ name: '' }] },
      })
    ).product;
    const setStatus = (status: string) =>
      rpc(request, origin, 'GroupBuyService/UpdateGroupBuyStatus', { id, status });
    await setStatus('LIFECYCLE_STATUS_OPEN');
    const specId = product.specs[0].id as string;
    await rpc(request, origin, 'GroupBuyService/SaveMyOrder', {
      groupBuyId: id,
      items: [{ specId, quantity: 1 }],
      contact: { platform: 'CONTACT_PLATFORM_LINE', handle: '@me' },
      pickup: { type: 'PICKUP_TYPE_SELF' },
    });

    await page.goto('/me');
    await page.getByRole('link', { name: '刪除我的資料' }).click();
    await expect(page).toHaveURL('/me/delete');
    await expect(page.getByRole('heading', { level: 1, name: '刪除我的資料' })).toBeFocused();
    await expect(page.getByRole('heading', { name: '現在還不能刪除' })).toBeVisible();
    for (const reason of ['還有商品沒取貨', '還沒付清', '你開的團購還沒封存']) {
      await expect(page.getByText(reason)).toBeVisible();
    }
    await expect(page.getByRole('button', { name: '永久刪除' })).toHaveCount(0);
    await shoot(page, 'blocked', width);
    const links = page.getByRole('link', { name: `查看${title}` });
    await links.first().click();
    await expect(page).toHaveURL(`/g/${id}/order`);
    await page.goBack();
    await links.last().click();
    await expect(page).toHaveURL(new RegExp(`/manage/g/${id}`));

    await setStatus('LIFECYCLE_STATUS_ARCHIVED');
    await page.goto('/me/delete');
    const button = page.getByRole('button', { name: '永久刪除' });
    await expect(button).toBeDisabled();
    const input = page.getByRole('textbox', { name: /確認刪除/ });
    await input.fill('別的名字');
    await expect(button).toBeDisabled();
    await input.fill(name);
    await expect(button).toBeEnabled();
    await shoot(page, 'ready', width);
    const cookies = await page.context().cookies();
    await button.click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByText('已刪除你的資料')).toBeVisible();
    await page.screenshot({ path: `e2e/screenshots/7-6b/done-${width}.png` });

    // The old cookie, put back, signs nobody in; the page sends to login.
    await page.context().addCookies(cookies);
    expect((await rpc(request, origin, 'UserService/GetMe', {})).me).toBeUndefined();
    await page.goto('/me/delete');
    await expect(page).toHaveURL(/\/login/);

    await signIn(page, name);
    const again = (await rpc(request, origin, 'UserService/GetMe', {})).me;
    expect(again.id).not.toBe(oldId);
    await page.goto(`/g/${id}`);
    await expect(page.getByText(name)).toHaveCount(0);
  });
}
