import {
  expect,
  test,
  type APIRequestContext,
  type Browser,
  type Locator,
  type Page,
} from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, resetSeed } from './seed-reset';

// End-to-end flow 12: bundles (套組). In the seeded 「公仔盒玩團」 organizer1
// makes a bundle product of four sub-items, user3 opens a bundle of it and
// claims two, user4 claims, drops and claims again, a guest sees counts
// only, and the organizer orders it early while user4 swaps a claim. Then the
// seeded bundle (user2's, 7 of 12 claimed) is settled by closing the group
// buy, changes owner and is reopened. Walked at both widths, each from a
// freshly seeded database (E2E_SEED_RESET).
//
// ¥1,000 at 0.22, rounded down, is NT$220 a piece.

const GROUP_BUY = '公仔盒玩團';
const SEEDED = '貓咪公仔盒（全 12 款）';
const MADE = '小熊盒玩（全 4 款）';

async function signedIn(
  browser: Browser,
  baseURL: string | undefined,
  width: number,
  name?: string,
  role = 'user',
): Promise<Page> {
  const height = width < 600 ? 844 : 900;
  const context = await browser.newContext({ baseURL, viewport: { width, height } });
  context.setDefaultTimeout(30_000);
  const page = await context.newPage();
  if (name) await devLogin(page, name, role);
  return page;
}

async function call<T>(request: APIRequestContext, origin: string, rpc: string, data: object) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${rpc}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data,
  });
  expect(res.ok(), await res.text()).toBe(true);
  return (await res.json()) as T;
}

async function groupBuyId(request: APIRequestContext, origin: string): Promise<string> {
  const listed = await call<{
    groupBuys: { groupBuy: { id: string; settings: { title: string } } }[];
  }>(request, origin, 'ListManagerGroupBuys', { page: { limit: 100, offset: 0 } });
  const found = listed.groupBuys.find((g) => g.groupBuy.settings.title === GROUP_BUY);
  if (!found) throw new Error(`${GROUP_BUY} is not in the organizer1 list; did the seed run?`);
  return found.groupBuy.id;
}

async function productId(request: APIRequestContext, origin: string, gb: string, name: string) {
  const res = await call<{ products: { id: string; name: string }[] }>(
    request,
    origin,
    'GetGroupBuy',
    {
      id: gb,
    },
  );
  const found = res.products.find((p) => p.name === name);
  if (!found) throw new Error(`no product ${name}`);
  return found.id;
}

/** The user ID of a member who claimed something of the product, as a manager reads it. */
async function userId(
  request: APIRequestContext,
  origin: string,
  gb: string,
  product: string,
  name: string,
): Promise<string> {
  const res = await call<{
    bundles: {
      pieces: { shares?: { person: { displayName: string; userId: string } }[] }[];
    }[];
  }>(request, origin, 'ListBundles', {
    groupBuyId: gb,
    productId: product,
    page: { limit: 100, offset: 0 },
  });
  const person = res.bundles
    .flatMap((b) => b.pieces.flatMap((p) => p.shares ?? []))
    .map((s) => s.person)
    .find((p) => p.displayName === name);
  if (!person) throw new Error(`${name} claimed nothing of ${product}`);
  return person.userId;
}

/** A bundle's article on the member's product page. */
const bundle = (page: Page, number = 1): Locator =>
  page
    .getByRole('region', { name: '各套' })
    .locator('article')
    .nth(number - 1);

async function claim(page: Page, piece: string) {
  await page.getByRole('button', { name: `認領第 1 套的 ${piece}`, exact: true }).click();
  await expect(
    page.getByRole('button', { name: `取消認領第 1 套的 ${piece}`, exact: true }),
  ).toBeVisible();
}

async function drop(page: Page, piece: string) {
  await page.getByRole('button', { name: `取消認領第 1 套的 ${piece}`, exact: true }).click();
  await expect(
    page.getByRole('button', { name: `認領第 1 套的 ${piece}`, exact: true }),
  ).toBeVisible();
}

async function changeStatus(page: Page, gb: string, segment: string, action: string) {
  await page.goto(`/manage/g/${gb}/settings`);
  await page.locator('#status').getByText(segment, { exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: action }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
}

for (const width of [390, 1360]) {
  test(`flow 12: bundles at ${width}`, async ({ browser, baseURL }) => {
    test.setTimeout(300_000);
    resetSeed();
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const host = await signedIn(browser, baseURL, width, 'organizer1', 'organizer');
    const owner = await signedIn(browser, baseURL, width, 'user3');
    const member = await signedIn(browser, baseURL, width, 'user4');
    const first = await signedIn(browser, baseURL, width, 'user2');
    const guest = await signedIn(browser, baseURL, width);
    const gb = await groupBuyId(host.request, origin);

    // 1. A bundle product whose sub-items are ¥100 short cannot be saved.
    await host.goto(`/manage/g/${gb}/products`);
    await host.getByRole('button', { name: '新增商品' }).click();
    const editor = host.getByRole('dialog');
    await editor.getByRole('button', { name: '套組', exact: true }).click();
    await editor.getByLabel('商品名稱').fill(MADE);
    await editor.getByLabel('一套的價格（JPY）').fill('4000');
    await editor.getByRole('radio', { name: '成員可以自己當主人' }).check();
    await editor.getByLabel('最多幾套').fill('2');
    for (const [i, name] of ['A 款', 'B 款', 'C 款', 'D 款'].entries()) {
      if (i > 0) await editor.getByRole('button', { name: '新增子項目' }).click();
      await editor.getByLabel('子項目名稱').nth(i).fill(name);
      await editor
        .getByLabel('每個的價格（JPY）')
        .nth(i)
        .fill(i === 3 ? '900' : '1000');
    }
    const save = editor.getByRole('button', { name: '新增', exact: true });
    await expect(editor.getByTestId('piece-sum')).toHaveText('子項目合計 ¥3,900，還差 ¥100');
    await expect(save).toBeDisabled();
    await expect(editor.getByText('合計必須等於一套的價格才能儲存')).toBeVisible();
    expect(await seriousViolations(host)).toEqual([]);
    await editor.getByRole('button', { name: '全部平均' }).click();
    await expect(editor.getByTestId('piece-sum')).toHaveText('子項目合計 ¥4,000 ＝ 一套 ¥4,000');
    await save.click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    const made = await productId(host.request, origin, gb, MADE);

    // 2. A member opens the first bundle with two pieces and sees the most they may pay.
    await owner.goto(`/g/${gb}/p/${made}`);
    await owner.getByRole('button', { name: '開新的一套（我當主人）' }).click();
    const opening = owner.getByRole('dialog');
    await opening.getByRole('button', { name: '增加 A 款' }).click();
    await opening.getByRole('button', { name: '增加 B 款' }).click();
    await expect(opening.getByTestId('estimate')).toContainText('NT$880');
    expect(await seriousViolations(owner)).toEqual([]);
    await opening.getByRole('button', { name: '開這一套，我當主人' }).click();
    await expect(owner.getByRole('dialog')).toHaveCount(0);
    await expect(bundle(owner).getByTestId('owned')).toContainText('你是第 1 套的主人');

    // 3. Another member claims, drops and claims again; the owner cannot cancel.
    await member.goto(`/g/${gb}/p/${made}`);
    await claim(member, 'C 款');
    await drop(member, 'C 款');
    await claim(member, 'C 款');
    await owner.reload();
    await expect(bundle(owner).getByTestId('owned')).toBeVisible();
    await expect(owner.getByRole('button', { name: '取消這一套' })).toHaveCount(0);

    // 4. A guest sees how many were claimed, not by whom.
    await guest.goto(`/g/${gb}/p/${made}`);
    await expect(bundle(guest).getByTestId('tally')).toHaveText('已認領 3 / 4');
    await expect(bundle(guest)).not.toContainText('user3');
    await expect(bundle(guest)).not.toContainText('user4');

    // 5. The organizer orders it early while the member swaps a claim.
    await host.goto(`/manage/g/${gb}/progress`);
    await host.getByRole('button', { name: `提前下單：${MADE} 第 1 套` }).click();
    const order = host.getByRole('dialog');
    await expect(order.getByRole('heading', { name: '現在就下單？' })).toBeVisible();
    await expect(order.getByTestId('order-line')).toContainText('D 款');
    expect(await seriousViolations(host)).toEqual([]);
    await drop(member, 'C 款');
    await claim(member, 'D 款');
    await order.getByRole('button', { name: '下單，1 個歸主人' }).click();
    await expect(order.getByTestId('flow-notice')).toContainText('剛剛有變動，請再確認一次');
    await expect(order.getByTestId('order-line')).toContainText('C 款');
    await order.getByRole('button', { name: '下單，1 個歸主人' }).click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    await member.reload();
    await expect(bundle(member).getByTestId('state')).toBeVisible();
    await expect(member.getByRole('button', { name: /認領第 1 套/ })).toHaveCount(0);

    // 6. The seeded bundle: closing settles it, then its owner changes and it reopens.
    const seeded = await productId(host.request, origin, gb, SEEDED);
    await changeStatus(host, gb, '已截止', '改成已截止');
    await first.goto(`/g/${gb}/order`);
    const mine = first.locator('app-my-bundle').filter({ hasText: SEEDED });
    await expect(mine.getByTestId('claimed')).toContainText('NT$660');
    await expect(mine.getByTestId('fallen')).toContainText('NT$1,100');
    await expect(mine.getByTestId('total')).toContainText('NT$1,760');

    const next = await userId(host.request, origin, gb, seeded, 'user3');
    await host.goto(`/manage/g/${gb}/progress`);
    await host.getByRole('button', { name: `換主人：${SEEDED} 第 1 套` }).click();
    const change = host.getByRole('dialog');
    await change.getByTestId('user-id').fill(next);
    await change.getByRole('button', { name: '查詢' }).click();
    await expect(change.getByTestId('change-text')).toContainText('歸「user2」的 5 個');
    await expect(change.getByTestId('change-text')).toContainText('NT$1,100');
    expect(await seriousViolations(host)).toEqual([]);
    await change.getByRole('button', { name: '換主人', exact: true }).click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    const card = host.getByRole('article', { name: `${SEEDED} 第 1 套` });
    await expect(card).toContainText('主人 user3');
    await card.getByRole('button', { name: `看子項目：${SEEDED} 第 1 套` }).click();
    await expect(card.getByTestId('owner-total')).toHaveText(
      '主人「user3」在這一套：自己認領 NT$440，沒人認領的 NT$1,100，共 NT$1,540',
    );
    expect(await seriousViolations(host)).toEqual([]);

    await changeStatus(host, gb, '開放中', '重新開放');
    await owner.goto(`/g/${gb}/p/${seeded}`);
    await expect(bundle(owner).getByTestId('owned')).toContainText(
      '截止時沒人認領的會歸你：5 個，NT$1,100。',
    );
    await expect(bundle(owner).getByText('歸主人', { exact: true })).toHaveCount(0);
    await expect(bundle(owner).getByTestId('tally')).toHaveText('已認領 7 / 12');
  });
}
