import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Stage 4 exit condition: one group buy goes from opening to everybody's items
// being 發送完成 or 失敗, through short arrivals, a failure, an overseas hand-over,
// a shared cost and a top-up, with every step done on screen (no RPC calls; the
// dev login URL is the only shortcut), at 1360 and at 390 width. The organizer
// and the members use the same width. The manager functions that are not on the
// lifecycle path (替別人建單, 重新計價, 退回, 取貨方式 ...) get a short step each.
// Screenshots go to e2e/screenshots/stage-4-<step>-<width>.png.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`
// (or E2E_STACK_URL and E2E_DEV_URL set to a compose stack's origin).

const NOTICE = '價格已含代購費與海外運費。\n先付款才會下單。';

async function signIn(page: Page, name: string, role: 'user' | 'organizer'): Promise<void> {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function shot(page: Page, step: string, width: number): Promise<void> {
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/stage-4-${step}-${width}.png`, fullPage: true });
}

/** Axe on the page as it stands; the message names the page so a failure is findable. */
async function clean(page: Page): Promise<void> {
  const found = await seriousViolations(page);
  expect(found, `axe on ${page.url()}`).toEqual([]);
}

/** NT$1,030 -> 1030 */
function money(text: string | null): number {
  return Number((text ?? '').replace(/[^\d.-]/g, ''));
}

/** A member orders through the screens: pick quantities, notice, pickup, contact, send. */
async function memberOrders(
  browser: Browser,
  baseURL: string | undefined,
  size: { width: number; height: number },
  name: string,
  groupBuyId: string,
  lines: [string, number][],
): Promise<{ context: BrowserContext; page: Page }> {
  const context = await browser.newContext({ baseURL, viewport: size });
  const page = await context.newPage();
  await signIn(page, name, 'user');
  await page.goto(`/g/${groupBuyId}`);
  for (const [label, count] of lines) {
    for (let i = 0; i < count; i++) {
      await page.getByRole('button', { name: `增加 ${label}`, exact: true }).click();
    }
  }
  await page.getByRole('button', { name: '下一步：注意事項' }).filter({ visible: true }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/notice$`));
  await page.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' }).check();
  await page.getByRole('button', { name: '同意並繼續' }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/checkout$`));
  await page.locator('label.option', { hasText: '自取' }).click();
  await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await page.getByLabel('ID', { exact: true }).fill(`line-${name}`);
  await page.getByRole('button', { name: '確認訂單內容' }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/confirm$`));
  await page.getByRole('button', { name: '送出訂單' }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/order$`));
  return { context, page };
}

/** A member reports a transfer; `amount` unset keeps the amount the form starts with (what is due). */
async function reportTransfer(
  page: Page,
  groupBuyId: string,
  last5: string,
  amount?: string,
): Promise<void> {
  await page.goto(`/g/${groupBuyId}/order`);
  await page.getByRole('link', { name: '回報付款' }).first().click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/order/pay$`));
  await page.getByLabel('你的轉帳帳號後五碼').fill(last5);
  if (amount) await page.getByLabel('金額（NT$）').fill(amount);
  await page.getByRole('button', { name: '送出，等待確認' }).click();
  await expect(page).toHaveURL(new RegExp(`/g/${groupBuyId}/order$`));
  await expect(page.getByTestId('payment').first()).toContainText('待確認');
}

async function goTab(page: Page, label: string, path: string): Promise<void> {
  // A phone's sub-page (整批推進, 出貨) has only its way back to the tab (7-2 H7).
  const tabs = page.getByRole('navigation', { name: '團購管理', includeHidden: true });
  await expect(tabs).toBeAttached();
  if (!(await tabs.isVisible())) {
    await page.locator('a.back').filter({ visible: true }).click();
    await expect(tabs).toBeVisible();
  }
  await page
    .getByRole('navigation', { name: '團購管理' })
    .getByRole('link', { name: new RegExp(`^${label}`) })
    .click();
  await expect(page).toHaveURL(new RegExp(`/${path}$`));
}

/** Pieces per status label, summed from the phone cards (they are in the DOM at every width). */
async function tally(page: Page): Promise<Record<string, number>> {
  const tags = await page.locator('[data-testid="progress-cards"] ui-tag').allTextContents();
  const out: Record<string, number> = {};
  for (const tag of tags) {
    const m = /^(\S+)\s+(\d+)$/.exec(tag.replace(/\s+/g, ' ').trim());
    if (m) out[m[1]] = (out[m[1]] ?? 0) + Number(m[2]);
  }
  return out;
}

/** On the batch page: choose 從 (by its status name) and 改成. */
async function batchPick(page: Page, from: string, to: string): Promise<void> {
  const fromSelect = page.getByTestId('batch-from');
  const value = await fromSelect
    .locator('option', { hasText: new RegExp(`^\\s*${from}（`) })
    .getAttribute('value');
  await fromSelect.selectOption(value ?? '');
  await page.getByTestId('batch-to').selectOption({ label: to });
}

const orderRow = (page: Page, name: string) =>
  page.getByTestId('orders-table').locator('tbody tr', { hasText: name });

/** On a phone a row shows the essentials; 調整訂單 is in the part that opens. */
async function adjustOrder(page: Page, name: string) {
  const row = orderRow(page, name);
  const opener = row.getByRole('button', { name: `${name}的其他資料` });
  await expect(row).toBeVisible();
  if (await opener.isVisible()) await opener.click();
  await row.getByRole('link', { name: '調整訂單' }).click();
}

for (const [width, height] of [
  [1360, 900],
  [390, 844],
]) {
  test(`stage 4: a group buy from opening to everything sent, at ${width}px`, async ({
    browser,
    baseURL,
  }) => {
    test.setTimeout(420_000);
    const size = { width, height };
    const phone = width < 768;
    const run = Date.now().toString(36);
    const names = {
      m1: `小明-${run}`,
      m2: `小華-${run}`,
      m3: `小芸-${run}`,
      m4: `小白-${run}`,
    };
    const title = `階段四 日本零食團購 ${run}`;
    const WHITE = '白巧克力';
    const BLACK = '黑巧克力';
    const CHIPS = '札幌薯條三兄弟';
    const VITA = '合利他命 EX PLUS';

    const orgContext = await browser.newContext({ baseURL, viewport: size });
    const org = await orgContext.newPage();
    await signIn(org, `主辦-${run}`, 'organizer');

    // ---- 1. The organizer opens a group buy ----
    await org.goto('/manage/g/new');
    await org.getByLabel('標題').fill(title);
    await org.getByLabel('報價匯率').fill('0.215');
    await org.getByLabel(/^注意事項/).fill(NOTICE);
    await org.getByTestId('pickup-self').getByRole('checkbox', { name: '自取' }).check();
    await org.getByLabel('自取的備註').fill('面交（限雙北）');
    await org.getByTestId('pickup-home').getByRole('checkbox', { name: '宅配' }).check();
    await org.getByLabel('宅配的運費').fill('60');
    await org.getByRole('checkbox', { name: '轉帳' }).check();
    await org.getByLabel('轉帳說明（成員回報付款時會看到）').fill('玉山銀行（808）\n戶名：小安');
    await org.getByRole('button', { name: '建立團購' }).click();
    await expect(org).toHaveURL(/\/manage\/g\/[0-9a-f-]+\/settings$/);
    const id = org.url().split('/').at(-2) as string;
    await expect(org.getByRole('heading', { name: title, level: 1 })).toBeVisible();

    await goTab(org, '商品', 'products');
    const dialog = org.getByRole('dialog');
    // A product with two specs.
    await org.getByRole('button', { name: '新增商品' }).click();
    await dialog.getByLabel('商品名稱').fill('白色戀人 18 枚入');
    await dialog.getByLabel('原始價格（JPY）').fill('1490');
    await dialog.getByRole('button', { name: '加規格' }).click();
    await expect(dialog.getByLabel('規格名稱')).toHaveCount(2);
    await dialog.getByLabel('規格名稱').nth(0).fill(WHITE);
    await dialog.getByLabel('規格名稱').nth(1).fill(BLACK);
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    // Two products without specs.
    for (const [name, price] of [
      [CHIPS, '800'],
      [VITA, '2480'],
    ]) {
      await org.getByRole('button', { name: '新增商品' }).click();
      await dialog.getByLabel('商品名稱').fill(name);
      await dialog.getByLabel('原始價格（JPY）').fill(price);
      await dialog.getByRole('button', { name: '新增', exact: true }).click();
      await expect(dialog).toHaveCount(0);
    }
    await expect(org.getByRole('heading', { name: '商品 3 項' })).toBeVisible();
    await expect(org.getByTestId('spec-row')).toHaveCount(2);
    await shot(org, '1-products', width);

    await goTab(org, '設定', 'settings');
    const status = org.getByRole('group', { name: '狀態' });
    await status.getByRole('button', { name: '開放中' }).click();
    await dialog.getByRole('button', { name: '改成開放中' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(status.getByRole('button', { name: '開放中' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    // ---- 2. Members order through the member screens and report payments ----
    // Orders are allocated by order time, so they go one after the other.
    const m1 = await memberOrders(browser, baseURL, size, names.m1, id, [
      [WHITE, 2],
      [BLACK, 1],
      [CHIPS, 1],
    ]);
    const m2 = await memberOrders(browser, baseURL, size, names.m2, id, [
      [WHITE, 1],
      [VITA, 1],
    ]);
    const m3 = await memberOrders(browser, baseURL, size, names.m3, id, [
      [WHITE, 2],
      [BLACK, 1],
      [CHIPS, 1],
    ]);
    await shot(m1.page, '2-member-order', width);
    // 小明 pays all of it, 小華 reports too little, 小芸 pays all of it.
    await reportTransfer(m1.page, id, '11111');
    await reportTransfer(m2.page, id, '22222', '100');
    await reportTransfer(m3.page, id, '33333');

    // ---- 付款: confirm 小明, reject 小華 with a reason ----
    await goTab(org, '付款', 'payments');
    const cards = org.getByTestId('payment-cards');
    await expect(cards.locator('.card')).toHaveCount(3);
    await clean(org);
    await shot(org, '2-payments', width);
    const card1 = cards.locator('.card', { hasText: names.m1 });
    await card1.getByRole('button', { name: new RegExp(`^確認 ${names.m1} 的`) }).click();
    await expect(card1).toContainText('已付清');
    const card2 = cards.locator('.card', { hasText: names.m2 });
    await card2.getByRole('button', { name: new RegExp(`^退回 ${names.m2} 的`) }).click();
    await dialog.locator('textarea').fill('金額對不上');
    await dialog.getByRole('button', { name: '退回', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(card2).toContainText('尚未付款');
    await m2.page.goto(`/g/${id}/order`);
    await expect(m2.page.getByTestId('payment').first()).toContainText('已退回');
    await expect(m2.page.getByTestId('payment').first()).toContainText('退回原因：金額對不上');

    // ---- 訂單 list: search and filters ----
    await goTab(org, '訂單', 'orders');
    await expect(org.getByRole('button', { name: '全部 3' })).toBeVisible();
    await org.getByTestId('orders-search').fill(names.m2);
    await expect(org.getByTestId('orders-table').locator('tbody tr')).toHaveCount(1);
    await org.getByTestId('orders-search').fill('');
    await expect(org.getByTestId('orders-table').locator('tbody tr')).toHaveCount(3);
    await org.getByRole('button', { name: /^未付清/ }).click();
    await expect(org.getByRole('button', { name: /^未付清/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await expect(orderRow(org, names.m2)).toHaveCount(1);
    await expect(orderRow(org, names.m1)).toHaveCount(0);
    await org.getByRole('button', { name: /^全部/ }).click();
    await expect(org.getByTestId('orders-table').locator('tbody tr')).toHaveCount(3);
    await clean(org);
    await shot(org, '2-orders', width);

    // ---- 調整訂單 on 小華: quantity, 加減項, 取貨方式, 記一筆收款 ----
    await adjustOrder(org, names.m2);
    await expect(org.getByTestId('order-title')).toHaveText(`調整${names.m2}的訂單`);
    await org.getByRole('button', { name: '加入其他商品' }).click();
    const plusChips = dialog.getByRole('button', { name: `增加 ${CHIPS}`, exact: true });
    await plusChips.click();
    await plusChips.click();
    await dialog.getByRole('button', { name: '加入 2 件' }).click();
    await expect(dialog).toHaveCount(0);
    const chipsLine = org.locator('[data-spec]', { hasText: CHIPS });
    await chipsLine.locator('ui-stepper button').first().click();
    await expect(chipsLine.locator('ui-stepper input')).toHaveValue('1');
    await org.getByTestId('save-order').click();
    await expect(org.getByText('已儲存')).toBeVisible();
    await expect(org.getByTestId('save-order')).toBeDisabled();
    // 加減項: add, then edit it into a discount.
    await org.getByTestId('adj-label').fill('包材');
    await org.getByTestId('adj-amount').fill('30');
    await org.getByRole('button', { name: '新增' }).click();
    const adjustment = org.locator('[data-adjustment]', { hasText: '包材' });
    await expect(adjustment).toContainText('NT$30');
    await adjustment.getByRole('button', { name: '編輯' }).click();
    await org.getByTestId('adj-label').fill('老客戶折讓');
    await org.getByTestId('adj-amount').fill('-50');
    await org.getByRole('button', { name: '儲存修改' }).click();
    await expect(org.locator('[data-adjustment]')).toContainText('老客戶折讓');
    // 取貨方式: from 自取 to 宅配.
    await org.getByRole('button', { name: '改取貨方式' }).click();
    await dialog.locator('label.option', { hasText: '宅配' }).click();
    await dialog.getByLabel('地址').fill('台北市大安區和平東路一段 1 號');
    await dialog.getByLabel('收件人姓名').fill('王小華');
    await dialog.getByLabel('手機').fill('0912345678');
    await dialog.getByRole('button', { name: '改取貨方式' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(org.getByRole('heading', { name: '取貨方式' }).locator('..')).toContainText(
      '宅配',
    );
    // 記一筆收款: the whole amount in cash, confirmed at once.
    const payable2 = money(await org.getByTestId('payable').textContent());
    await org.getByRole('button', { name: '記一筆收款' }).click();
    await dialog.getByTestId('pay-method').selectOption({ label: '現金' });
    await dialog.getByTestId('pay-amount').fill(String(payable2));
    await dialog.getByRole('button', { name: '記下收款' }).click();
    await expect(dialog).toHaveCount(0);
    const cash = org.locator('[data-payment]', { hasText: '現金' });
    await expect(cash).toContainText('已確認');
    await expect(org.locator('[data-payment]', { hasText: '已退回' })).toContainText(
      '退回原因：金額對不上',
    );
    await clean(org);
    await shot(org, '2-adjust', width);

    // ---- 替別人建單: 小白 has no order; the organizer makes one ----
    const m4Context = await browser.newContext({ baseURL, viewport: size });
    const m4 = await m4Context.newPage();
    await signIn(m4, names.m4, 'user');
    await m4.goto('/me');
    const m4Id = ((await m4.getByTestId('user-id').textContent()) ?? '').trim();
    expect(m4Id).not.toBe('');
    await goTab(org, '訂單', 'orders');
    await org.getByRole('link', { name: '替別人建單' }).click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/orders/new$`));
    await org.getByTestId('lookup-id').fill(m4Id);
    await clean(org);
    await org.getByRole('button', { name: '查詢' }).click();
    await expect(org.getByTestId('order-title')).toHaveText(`替${names.m4}建單`);
    await org.getByTestId('contact-platform').selectOption({ label: 'LINE' });
    await org.getByTestId('contact-handle').fill('m4-line');
    await org.getByRole('button', { name: '加入其他商品' }).click();
    await dialog.getByRole('button', { name: `增加 ${CHIPS}`, exact: true }).click();
    await dialog.getByRole('button', { name: '加入 1 件' }).click();
    await expect(dialog).toHaveCount(0);
    await clean(org);
    await shot(org, '2-new-order', width);
    await org.getByTestId('save-order').click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/orders/[0-9a-f-]{36}$`));
    await expect(org.getByTestId('order-title')).toHaveText(`調整${names.m4}的訂單`);
    await org.getByRole('button', { name: '改取貨方式' }).click();
    await dialog.locator('label.option', { hasText: '自取' }).click();
    await dialog.getByRole('button', { name: '改取貨方式' }).click();
    await expect(dialog).toHaveCount(0);
    await m4Context.close();

    // ---- 3. 到貨進度: everything is ordered, one spec arrives short ----
    await goTab(org, '到貨進度', 'progress');
    await expect(org.getByRole('heading', { level: 2, name: '到貨進度' })).toBeVisible();
    await expect(org.locator('.card').nth(0)).toContainText('4 人');
    await expect(org.locator('.card').nth(1)).toContainText('12 件');
    await clean(org);
    await shot(org, '3-progress-start', width);
    await org.getByTestId('batch-link').click();
    await expect(org.getByTestId('batch-confirm')).toHaveText('確認：12 件改為下單完成');
    await clean(org);
    await org.getByTestId('batch-confirm').click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect.poll(() => tally(org)).toEqual({ 下單完成: 12 });

    // ---- 4. 標記失敗 on 調整訂單: 小芸's 黑巧克力; her payment is confirmed there ----
    await goTab(org, '訂單', 'orders');
    await adjustOrder(org, names.m3);
    const pending = org.locator('[data-payment]', { hasText: '待確認' });
    await pending.getByRole('button', { name: '確認' }).click();
    await expect(dialog.getByRole('heading', { name: '確認這筆付款？' })).toBeVisible();
    await dialog.getByRole('button', { name: '確認付款' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(org.locator('[data-payment]', { hasText: '轉帳' })).toContainText('已確認');
    await org
      .locator('[data-item]', { hasText: BLACK })
      .getByRole('button', { name: '標為失敗' })
      .click();
    await expect(dialog).toContainText('失敗不能復原，這些數量不再算錢');
    await dialog.getByRole('button', { name: '標記 1 件失敗' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(
      org.locator('[data-item]', { hasText: BLACK }).locator('ui-tag', { hasText: /^失敗$/ }),
    ).toBeVisible();
    await clean(org);
    await shot(org, '4-fail-item', width);

    // ---- 3 again: 下單完成 → 海外抵達; 白巧克力 arrives 3 of 5 ----
    await goTab(org, '到貨進度', 'progress');
    await expect.poll(() => tally(org)).toEqual({ 下單完成: 11, 失敗: 1 });
    await org.getByTestId('batch-link').click();
    await batchPick(org, '下單完成', '海外抵達');
    const whiteRow = org.locator('tbody.item', { hasText: WHITE });
    await expect(whiteRow.locator('input.qty')).toHaveValue('5');
    await whiteRow.locator('input.qty').fill('3');
    await expect(whiteRow).toHaveClass(/is-changed/);
    await expect(whiteRow.locator('app-allocation-list li')).not.toHaveCount(0);
    await expect(org.locator('aside')).toContainText('1 個規格到貨不齊');
    await clean(org);
    await shot(org, '3-batch-short', width);
    await org.getByTestId('batch-confirm').click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect.poll(() => tally(org)).toEqual({ 下單完成: 2, 海外抵達: 9, 失敗: 1 });

    // ---- 4 again: the 2 missing 白巧克力 are marked 失敗 in one batch ----
    await org.getByTestId('batch-link').click();
    await batchPick(org, '下單完成', '失敗');
    await expect(org.locator('tbody.item')).toHaveCount(1);
    await expect(org.getByTestId('batch-confirm')).toHaveText('確認：2 件標記為失敗');
    await shot(org, '4-batch-fail', width);
    await org.getByTestId('batch-confirm').click();
    await expect(dialog).toContainText('標記失敗不能復原');
    await dialog.getByRole('button', { name: '標記 2 件失敗' }).click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect.poll(() => tally(org)).toEqual({ 海外抵達: 9, 失敗: 3 });

    // ---- 單一規格: 黑巧克力 moves on from the panel (desktop) or the sheet (phone) ----
    if (phone) {
      await org.locator('.spec-card', { hasText: BLACK }).click();
      const sheet = org.getByRole('dialog');
      await expect(sheet).toContainText(BLACK);
      await clean(org);
      await shot(org, '3-sheet', width);
      await sheet.getByRole('button', { name: '確認：1 件改為海外發送' }).click();
      await expect(sheet).toHaveCount(0);
    } else {
      await org.locator('.row-btn', { hasText: BLACK }).click();
      const panel = org.locator('aside app-spec-panel');
      await expect(panel.locator('h3')).toContainText(BLACK);
      await clean(org);
      await shot(org, '3-panel', width);
      await panel.getByRole('button', { name: '確認：1 件改為海外發送' }).click();
    }
    await expect.poll(() => tally(org)).toEqual({ 海外抵達: 8, 海外發送: 1, 失敗: 3 });

    // ---- 海外抵達 → 海外發送 for everything except 合利他命 (it is handed over abroad) ----
    await org.getByTestId('batch-link').click();
    await batchPick(org, '海外抵達', '海外發送');
    await org.getByRole('checkbox', { name: new RegExp(`選取 .*${VITA}`) }).uncheck();
    await expect(org.getByTestId('batch-confirm')).toHaveText('確認：7 件改為海外發送');
    await org.getByTestId('batch-confirm').click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect.poll(() => tally(org)).toEqual({ 海外抵達: 1, 海外發送: 8, 失敗: 3 });
    // 海外發送 → 國內抵達
    await org.getByTestId('batch-link').click();
    await batchPick(org, '海外發送', '國內抵達');
    await org.getByTestId('batch-confirm').click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
    await expect.poll(() => tally(org)).toEqual({ 海外抵達: 1, 國內抵達: 8, 失敗: 3 });
    await clean(org);
    await shot(org, '3-progress-domestic', width);

    // ---- 5. 海外交付: 小華's 合利他命 is still overseas ----
    await goTab(org, '訂單', 'orders');
    await expect(org.getByRole('button', { name: /^有貨可出/ })).toContainText('4');
    await orderRow(org, names.m2).getByRole('link', { name: '出貨' }).click();
    await expect(org).toHaveURL(/\/deliver$/);
    await expect(org.getByTestId('deliver-title')).toHaveText(`交給${names.m2}`);
    const vitaRow = org.locator('[data-item]', { hasText: VITA });
    await expect(vitaRow.getByRole('checkbox')).toBeDisabled();
    await expect(vitaRow).toContainText('還沒到台灣，現在不能交給他');
    await expect(org.getByTestId('deliver-submit')).toHaveText('標記這 2 件為發送完成');
    await org.getByTestId('overseas-switch').click();
    await expect(vitaRow.getByRole('checkbox')).toBeEnabled();
    await vitaRow.getByRole('checkbox').check();
    await expect(org.getByTestId('deliver-submit')).toHaveText('標記這 3 件為發送完成');
    await clean(org);
    await shot(org, '5-deliver-overseas', width);
    await org.getByTestId('deliver-submit').click();
    const done = org.getByTestId('deliver-done');
    await expect(done).toContainText(`已出貨給${names.m2}`);
    await clean(org);
    await shot(org, '5-delivered', width);
    await org.goto(`/manage/g/${id}/progress`);
    await expect.poll(() => tally(org)).toEqual({ 國內抵達: 6, 發送完成: 3, 失敗: 3 });

    // ---- 6. 費用: a 關稅 shared by amount, estimate, 確定分攤; 小明 now owes ----
    await goTab(org, '費用與獲利', 'costs');
    await org.getByRole('button', { name: '新增費用' }).click();
    await dialog.getByTestId('cost-kind').selectOption({ label: '關稅' });
    await dialog.getByTestId('cost-name').fill('關稅');
    await dialog.getByTestId('cost-amount').fill('300');
    await dialog.getByTestId('cost-shared').check();
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const costRow = org.getByTestId('costs-table').locator('tbody tr', { hasText: '關稅' });
    await expect(costRow).toContainText('預估中');
    const estimate = org.locator('section', { hasText: '關稅 NT$300 的預估分攤' });
    await expect(estimate.getByTestId('preview-total')).toHaveText(/^約 (29|30)\d$/);
    await clean(org);
    await shot(org, '6-cost-preview', width);
    await estimate.getByRole('button', { name: '確定分攤' }).click();
    await expect(dialog).toContainText('確定「關稅」的分攤？');
    await dialog.getByRole('button', { name: '確定分攤' }).click();
    await expect(dialog).toHaveCount(0);
    const confirmed = org.locator('section', { hasText: '關稅 NT$300 的分攤' });
    await expect(confirmed.getByTestId('confirmed-total')).toHaveText(/^(29|30)\d$/);
    await expect(confirmed).toContainText(names.m1);
    await clean(org);
    await shot(org, '6-cost-confirmed', width);

    // 小明 paid in full before: now 應補; he reports the top-up (補款).
    await m1.page.goto(`/g/${id}/order`);
    await expect(m1.page.getByTestId('difference')).toContainText('應補');
    const owed = money(await m1.page.getByTestId('difference').textContent());
    expect(owed).toBeGreaterThan(0);
    await shot(m1.page, '6-member-due', width);
    await m1.page.getByRole('link', { name: '回報付款' }).first().click();
    await expect(m1.page.getByLabel('金額（NT$）')).toHaveValue(String(owed));
    await m1.page.getByLabel('你的轉帳帳號後五碼').fill('44444');
    await m1.page.getByRole('button', { name: '送出，等待確認' }).click();
    await expect(m1.page).toHaveURL(new RegExp(`/g/${id}/order$`));
    await expect(m1.page.getByTestId('payment').filter({ hasText: '待確認' })).toHaveCount(1);
    // The organizer confirms the top-up.
    await goTab(org, '付款', 'payments');
    const topUp = cards.locator('.card', { hasText: names.m1 });
    await expect(topUp).toHaveCount(1);
    await topUp.getByRole('button', { name: new RegExp(`^確認 ${names.m1} 的`) }).click();
    await expect(topUp).toContainText('已付清');
    await m1.page.reload();
    await expect(m1.page.getByTestId('difference')).not.toContainText('應補');
    await shot(m1.page, '6-member-settled', width);

    // ---- 7. Deliver to everybody who has something in Taiwan ----
    await goTab(org, '訂單', 'orders');
    await org.getByRole('link', { name: '出貨' }).first().click();
    for (let i = 0; i < 6; i++) {
      await expect(org).toHaveURL(/\/deliver$/);
      await expect(org.getByTestId('deliver-submit')).toBeEnabled();
      if (i === 0) {
        await clean(org);
        await shot(org, '7-deliver', width);
      }
      await org.getByTestId('deliver-submit').click();
      await expect(done).toBeVisible();
      const next = done.getByRole('link', { name: /^下一位：/ });
      if ((await next.count()) === 0) break;
      await next.click();
      await expect(done).toHaveCount(0);
    }
    await expect(done).toContainText('沒有其他有貨可出的人');
    await done.getByRole('link', { name: '回訂單列表' }).click();
    await expect(org).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));
    await expect(org.getByRole('button', { name: /^有貨可出/ })).toContainText('0');
    const progress = async (name: string) =>
      ((await orderRow(org, name).locator('td[data-label="進度"]').textContent()) ?? '').trim();
    await expect.poll(() => progress(names.m1)).toBe('發送完成 4');
    await expect.poll(() => progress(names.m2)).toBe('發送完成 3');
    await expect.poll(() => progress(names.m4)).toBe('發送完成 1');
    for (const name of [names.m1, names.m2, names.m3, names.m4]) {
      expect(await progress(name), name).toMatch(/^(發送完成|失敗) \d+(・(發送完成|失敗) \d+)?$/);
    }
    expect(await progress(names.m3)).toBe('發送完成 1・失敗 3');
    await clean(org);
    await shot(org, '7-orders-done', width);
    await goTab(org, '到貨進度', 'progress');
    await expect.poll(() => tally(org)).toEqual({ 發送完成: 9, 失敗: 3 });
    await expect(org.getByText('目前沒有可以推進的商品')).toBeVisible();

    // ---- Extras on the same group buy, so each function is used at this width ----
    // 費用: add, share, 確定分攤, 取消分攤, 刪除.
    await goTab(org, '費用與獲利', 'costs');
    await org.getByRole('button', { name: '新增費用' }).click();
    await dialog.getByTestId('cost-kind').selectOption({ label: '國際運費' });
    await dialog.getByTestId('cost-name').fill('國際運費');
    await dialog.getByTestId('cost-amount').fill('150');
    await dialog.getByTestId('cost-shared').check();
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    const shipRow = org.getByTestId('costs-table').locator('tbody tr', { hasText: '國際運費' });
    await shipRow.getByRole('button', { name: '編輯 國際運費' }).click();
    await dialog.getByTestId('cost-amount').fill('180');
    await dialog.getByRole('button', { name: '儲存' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(shipRow).toContainText('NT$180');
    await org
      .locator('section', { hasText: '國際運費 NT$180 的預估分攤' })
      .getByRole('button', { name: '確定分攤' })
      .click();
    await dialog.getByRole('button', { name: '確定分攤' }).click();
    await expect(dialog).toHaveCount(0);
    await shipRow.getByRole('button', { name: '取消分攤' }).click();
    await dialog.getByRole('button', { name: '取消分攤' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(shipRow).toContainText('預估中');
    await shipRow.getByRole('button', { name: '刪除 國際運費' }).click();
    await dialog.getByRole('button', { name: '刪除', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(shipRow).toHaveCount(0);
    // 計價與匯率, then 重新計價 with the preview.
    await org.getByTestId('pricing-rate').fill('0.22');
    await org.getByTestId('pricing-actual').fill('0.19');
    await org.getByRole('button', { name: '儲存', exact: true }).click();
    await expect(org.getByText('已儲存計價與匯率')).toBeVisible();
    await org.getByRole('button', { name: '以目前匯率重新計價所有訂單' }).click();
    await expect(dialog).toContainText('把所有訂單改用報價匯率 0.22');
    await expect(dialog.getByTestId('reprice-table')).toContainText(names.m1);
    await clean(org);
    await shot(org, '8-reprice', width);
    await dialog.getByTestId('reprice-apply').click();
    await expect(dialog).toHaveCount(0);
    await expect(org.getByText('已重新計價')).toBeVisible();
    await clean(org);
    await shot(org, '8-costs', width);

    // 商品: edit one, add one.
    await goTab(org, '商品', 'products');
    await org.getByRole('button', { name: `編輯：${VITA}` }).click();
    await dialog.getByLabel('說明', { exact: false }).first().fill('在海外直接交給成員');
    await dialog.getByRole('button', { name: '儲存' }).click();
    await expect(dialog).toHaveCount(0);
    await org.getByRole('button', { name: '新增商品' }).click();
    await dialog.getByLabel('商品名稱').fill('KitKat 抹茶 12 枚');
    await dialog.getByLabel('原始價格（JPY）').fill('600');
    await dialog.getByRole('button', { name: '新增', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(org.getByRole('heading', { name: '商品 4 項' })).toBeVisible();
    await clean(org);
    await shot(org, '8-products', width);

    // 設定: change a field and save.
    await goTab(org, '設定', 'settings');
    await org.getByLabel('預定到貨說明').fill('全部已經發送完成');
    await org.getByRole('button', { name: '儲存', exact: true }).click();
    await expect(org.getByText('已儲存')).toBeVisible();
    await clean(org);
    await shot(org, '8-settings', width);

    for (const c of [m1.context, m2.context, m3.context, orgContext]) await c.close();
  });
}
