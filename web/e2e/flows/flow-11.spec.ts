import { expect, test, type Browser, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 11: proxy mode. organizer1 opens the seeded 「日本零食團購」
// (¥ at 0.22, rounded down) to proposals with a 3% fee; user5, who has no
// order there, proposes, the organizer accepts, rejects and lists for
// everybody what was proposed, and user4 sees nothing of it until then. Walked at both widths, each from a
// freshly seeded database (E2E_SEED_RESET).
//
// ¥12,800 × 3 is asked and ¥12,650 × 2 accepted: a piece is NT$2,783, its fee
// 3% of that, NT$83; 商品 5,566 and 代購費 166 make 5,732.

const FIRST = '限定玩偶';
const SECOND = '缺貨吊飾';
const THIRD = '改變心意的杯子';
const SOURCE = 'https://shop.example.com/items/';

async function signedIn(
  browser: Browser,
  baseURL: string | undefined,
  width: number,
  name: string,
  role: string,
): Promise<Page> {
  const height = width < 600 ? 844 : 900;
  const context = await browser.newContext({ baseURL, viewport: { width, height } });
  context.setDefaultTimeout(30_000);
  const page = await context.newPage();
  await devLogin(page, name, role);
  return page;
}

/** The member's own words for one thing, on the propose page. */
async function propose(
  page: Page,
  gb: string,
  name: string,
  price: string,
  quantity: string,
  first = false,
): Promise<void> {
  await page.goto(`/g/${gb}/proposals/new`);
  await page.getByLabel('來源連結').fill(SOURCE + encodeURIComponent(name));
  await page.getByLabel('名稱').fill(name);
  await page.getByLabel('原始價格（JPY）').fill(price);
  await page.getByLabel('數量').fill(quantity);
  if (first) {
    // The first time there is no order yet: how to reach them is asked too.
    await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
    await page.getByRole('textbox', { name: 'ID', exact: true }).fill('flow11_member');
    const agree = page.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' });
    if (await agree.count()) await agree.check();
  }
  await page.getByRole('button', { name: '送出' }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${gb}/proposals$`));
}

const card = (page: Page, name: string) =>
  page.locator('[data-proposal]').filter({ hasText: name });

/** The figure of the summary line labelled exactly `label`. */
const amount = (page: Page, label: string): Locator =>
  page
    .locator('ui-summary-line')
    .filter({ has: page.getByText(label, { exact: true }) })
    .locator('.value');

/** The organizer opens the group buy to proposals with a 3% fee, and saves. */
async function openToProposals(host: Page, gb: string): Promise<void> {
  await host.goto(`/manage/g/${gb}/settings`);
  await host.locator('#proxy summary').click();
  const proxy = host.locator('#proxy');
  await proxy.getByRole('checkbox', { name: '開放成員提出商品' }).check();
  await proxy.getByRole('radio', { name: '商品金額的百分比' }).check();
  await proxy.getByLabel('代購費百分比（%）').fill('3');
  await host.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(host.getByText('已儲存')).toBeVisible();
}

async function changeStatus(page: Page, gb: string, segment: string, action: string) {
  await page.goto(`/manage/g/${gb}/settings`);
  await page.locator('#status').getByText(segment, { exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: action }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
}

interface RawProduct {
  id: string;
  name: string;
  specs: { id: string; orderedQuantity?: number }[];
}

/** What GetGroupBuy answers to whoever is signed in on `page`, as text and read. */
async function rawGroupBuy(page: Page, origin: string, id: string) {
  const res = await page.request.post('/api/buygo.v1.GroupBuyService/GetGroupBuy', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: { id },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const text = await res.text();
  const body = JSON.parse(text) as { products?: RawProduct[]; proposedProducts?: RawProduct[] };
  return { text, products: body.products ?? [], proposed: body.proposedProducts ?? [] };
}

/** The ordered quantity of every listed spec, as this answer has it. */
const quantities = (products: RawProduct[]) =>
  Object.fromEntries(
    products.flatMap((p) => p.specs.map((s) => [s.id, s.orderedQuantity ?? 0] as const)),
  );

for (const width of [390, 1360]) {
  test(`flow 11: proxy mode at ${width}`, async ({ browser, baseURL }) => {
    test.setTimeout(300_000);
    resetSeed();
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const host = await signedIn(browser, baseURL, width, 'organizer1', 'organizer');
    const a = await signedIn(browser, baseURL, width, 'user5', 'user');
    const b = await signedIn(browser, baseURL, width, 'user4', 'user');
    const gb = await openGroupBuyId(host.request, origin);

    // 1. The organizer opens the group buy to proposals, with a 3% fee.
    await openToProposals(host, gb);
    const proxy = host.locator('#proxy');
    await host.reload();
    await host.locator('#proxy summary').click();
    // Visible first: the fold fades in, and contrast is read once it has.
    await expect(proxy.getByLabel('代購費百分比（%）')).toBeVisible();
    await expect(proxy.getByLabel('代購費百分比（%）')).toHaveValue('3');
    expect(await seriousViolations(host)).toEqual([]);

    const before = quantities((await rawGroupBuy(b, origin, gb)).products);

    // 2. A member without an order proposes, edits once and sees it waiting.
    await a.goto(`/g/${gb}`);
    await a.getByRole('button', { name: '提出商品' }).click();
    await expect(a).toHaveURL(new RegExp(`/g/${gb}/proposals/new$`));
    await propose(a, gb, FIRST, '12000', '3', true);
    await card(a, FIRST)
      .getByRole('link', { name: `修改 ${FIRST}` })
      .click();
    await a.getByLabel('原始價格（JPY）').fill('12800');
    await a.getByRole('button', { name: '送出' }).click();
    await expect(a).toHaveURL(new RegExp(`/g/${gb}/proposals$`));
    await expect(card(a, FIRST)).toContainText('待審核');
    await expect(card(a, FIRST)).toContainText('¥12,800 × 3');
    expect(await seriousViolations(a)).toEqual([]);

    // 3. While it waits, another member is told nothing of it.
    const listed4 = await host.request.post('/api/buygo.v1.GroupBuyService/ListProposals', {
      headers: { Origin: origin, 'Content-Type': 'application/json' },
      data: { groupBuyId: gb },
    });
    const { proposals } = (await listed4.json()) as { proposals: { id: string; name: string }[] };
    const waiting = proposals.find((p) => p.name === FIRST);
    if (!waiting) throw new Error(`${FIRST} is not waiting for review`);
    const early = await rawGroupBuy(b, origin, gb);
    expect(early.proposed).toEqual([]);
    for (const secret of [waiting.id, waiting.name, SOURCE + encodeURIComponent(FIRST)]) {
      expect(early.text).not.toContain(secret);
    }
    expect(quantities(early.products)).toEqual(before);
    await b.goto(`/g/${gb}`);
    await expect(b.getByRole('button', { name: '提出商品' })).toBeVisible();
    await expect(b.getByText(FIRST)).toHaveCount(0);

    // 4. The organizer changes price and quantity, then accepts.
    await host.goto('/');
    const todo = host.getByRole('link', { name: /1 筆提出的商品要審核/ });
    await expect(todo).toHaveAttribute('href', `/manage/g/${gb}/products/proposals`);
    await todo.click();
    await host.getByRole('button', { name: `接受 ${FIRST}` }).click();
    const accept = host.getByRole('dialog');
    await accept.getByLabel('原始價格（JPY）').fill('12650');
    await accept.getByLabel('數量').fill('2');
    await expect(accept.getByTestId('accept-preview')).toHaveText(
      '（單價 NT$2,783＋代購費 NT$83）× 2，共 NT$5,732',
    );
    await expect(accept.getByText('和成員填的不同；接受後直接成立，不用他同意。')).toBeVisible();
    expect(await seriousViolations(host)).toEqual([]);
    await accept.getByRole('button', { name: '接受', exact: true }).click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    await expect(host.getByText('沒有待審核的提出')).toBeVisible();

    await a.goto(`/g/${gb}/order`);
    await expect(a.getByText(`${FIRST} ×2`)).toBeVisible();
    await expect(a.getByText('代購費 NT$83 × 2')).toBeVisible();
    await expect(amount(a, '商品')).toHaveText('5,566');
    await expect(amount(a, '代購費')).toHaveText('166');
    await expect(amount(a, '應付')).toHaveText('NT$5,732');
    expect(await seriousViolations(a)).toEqual([]);

    // 3 again. Accepted, it is still only theirs: not on the page, not in the answer.
    const seen = await rawGroupBuy(host, origin, gb);
    const theirs = seen.proposed.find((p) => p.name === FIRST);
    if (!theirs) throw new Error(`the organizer is not given ${FIRST}`);
    const other = await rawGroupBuy(b, origin, gb);
    expect(other.proposed).toEqual([]);
    for (const secret of [theirs.id, theirs.name, ...theirs.specs.map((s) => s.id)]) {
      expect(other.text).not.toContain(secret);
    }
    expect(quantities(other.products)).toEqual(before);
    await b.goto(`/g/${gb}`);
    await expect(b.getByRole('button', { name: '提出商品' })).toBeVisible();
    await expect(b.getByText(FIRST)).toHaveCount(0);

    // 5. A second one is rejected with a reason; a third is withdrawn after
    // the group buy has closed, when it can no longer be edited.
    await propose(a, gb, SECOND, '900', '1');
    await host.goto(`/manage/g/${gb}/products/proposals`);
    await host.getByRole('button', { name: `拒絕 ${SECOND}` }).click();
    await host.getByRole('dialog').getByLabel('原因').fill('店家缺貨了');
    await host.getByRole('dialog').getByRole('button', { name: '拒絕', exact: true }).click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    await a.goto(`/g/${gb}/proposals`);
    await expect(card(a, SECOND)).toContainText('已拒絕');
    await expect(card(a, SECOND)).toContainText('原因：店家缺貨了');

    await propose(a, gb, THIRD, '500', '1');
    await changeStatus(host, gb, '已截止', '改成已截止');
    await a.goto(`/g/${gb}/proposals`);
    await expect(card(a, THIRD)).toContainText('團購已截止，不能再修改');
    await expect(a.getByRole('link', { name: `修改 ${THIRD}` })).toHaveCount(0);
    await a.getByRole('button', { name: `撤回 ${THIRD}` }).click();
    await a.getByRole('dialog').getByRole('button', { name: '撤回', exact: true }).click();
    await expect(card(a, THIRD)).toHaveCount(0);
    await changeStatus(host, gb, '開放中', '重新開放');

    // 6. Listed for everybody: the fee goes, and the other member can order it.
    await host.goto(`/manage/g/${gb}/products`);
    await host.getByRole('button', { name: `把 ${FIRST} 轉成上架商品` }).click();
    const convert = host.getByRole('dialog');
    await expect(convert).toContainText('「user5」這一筆的代購費 NT$166 會拿掉');
    await convert.getByRole('button', { name: '轉成上架商品' }).click();
    await expect(host.getByRole('dialog')).toHaveCount(0);
    await expect(host.getByRole('button', { name: `把 ${FIRST} 轉成上架商品` })).toHaveCount(0);

    await a.goto(`/g/${gb}/order`);
    await expect(a.getByText(`${FIRST} ×2`)).toBeVisible();
    await expect(amount(a, '商品')).toHaveText('5,566');
    await expect(amount(a, '代購費')).toHaveCount(0);
    await expect(amount(a, '應付')).toHaveText('NT$5,566');

    await b.goto(`/g/${gb}`);
    await expect(b.getByText(FIRST)).toBeVisible();
    const listed = (await rawGroupBuy(b, origin, gb)).products.find((p) => p.name === FIRST);
    if (!listed) throw new Error(`${FIRST} is not listed for the other member`);
    await b.getByRole('button', { name: `增加 ${FIRST}` }).click();
    await expect(b.getByText('NT$2,783').first()).toBeVisible();
    await b
      .getByRole('button', { name: /^下一步/ })
      .filter({ visible: true })
      .click();
    await b.getByRole('button', { name: '下一步：確認送出' }).click();
    await b
      .getByRole('button', { name: /^(送出|儲存)/ })
      .filter({ visible: true })
      .click();
    await expect(b).toHaveURL(new RegExp(`/g/${gb}/order$`));
    await expect(b.getByText(`${FIRST} ×1`)).toBeVisible();
    await expect(amount(b, '代購費')).toHaveCount(0);
    // The mask of their own seeded order, NT$484, and one of these.
    await expect(amount(b, '商品')).toHaveText('3,267');
    await expect(amount(b, '應付')).toHaveText('NT$3,267');
  });
}

// An order made by accepting a proposal has no pickup choice, and the server
// refuses any save until there is one: the dialog that reduces the line leads
// to where it is given.
test('flow 11: reducing a proposed line before a pickup is chosen', async ({
  browser,
  baseURL,
}) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const host = await signedIn(browser, baseURL, 390, 'organizer1', 'organizer');
  const member = await signedIn(browser, baseURL, 390, 'user5', 'user');
  const gb = await openGroupBuyId(host.request, origin);
  await host.goto(`/manage/g/${gb}/settings`);
  await host.locator('#basic summary').click();
  await host.locator('#basic').getByRole('button', { name: '注意事項' }).click();
  await host.getByLabel(/^注意事項/).fill('下單後恕不退換。');
  await host.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(host.getByText('已儲存')).toBeVisible();
  await openToProposals(host, gb);

  await propose(member, gb, FIRST, '12650', '2', true);
  await host.goto(`/manage/g/${gb}/products/proposals`);
  await host.getByRole('button', { name: `接受 ${FIRST}` }).click();
  await host.getByRole('dialog').getByRole('button', { name: '接受', exact: true }).click();
  await expect(host.getByRole('dialog')).toHaveCount(0);

  const reduce = async () => {
    await member.goto(`/g/${gb}/order`);
    await member.getByRole('button', { name: `減少數量：${FIRST}` }).click();
    const dialog = member.getByRole('dialog');
    await dialog.getByRole('button', { name: `減少 ${FIRST}` }).click();
    await dialog.getByRole('button', { name: '確定減少' }).click();
    return dialog;
  };
  const refused = await reduce();
  await expect(refused).toContainText('請選擇取貨方式');
  expect(await seriousViolations(member)).toEqual([]);
  await refused.getByRole('link', { name: '去「取貨與聯絡」' }).click();

  // Pickup and contact, then 送出訂單 with nothing listed chosen.
  await expect(member).toHaveURL(new RegExp(`/g/${gb}/checkout$`));
  await member.getByRole('radio', { name: /自取/ }).check();
  await member.getByRole('button', { name: '下一步：確認送出' }).click();
  await member.getByRole('button', { name: '送出訂單' }).filter({ visible: true }).click();
  await expect(member).toHaveURL(new RegExp(`/g/${gb}/order$`));
  await expect(member.getByText(`${FIRST} ×2`)).toBeVisible();

  await reduce();
  await expect(member.getByText('已減少數量')).toBeVisible();
  await expect(member.getByText(`${FIRST} ×1`)).toBeVisible();
  await expect(amount(member, '商品')).toHaveText('2,783');
  await expect(amount(member, '代購費')).toHaveText('83');
});
