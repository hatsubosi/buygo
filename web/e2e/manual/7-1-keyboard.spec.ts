import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { openEventId, openGroupBuyId, resetSeed } from '../flows/seed-reset';

// Work item 7-1, step 4: the five end-to-end flows with the keyboard only
// (Tab, Shift+Tab, Enter, Space, Esc, and typing into text fields), at 1360.
// A native <select> is reached with Tab and then set directly: choosing in
// its list with the arrow keys is the browser's own behaviour.
//
// The test fails when a control cannot be reached or used. What works but is
// awkward is written to the output and e2e/screenshots/7-1/keyboard.json:
// a focused control without a visible focus mark, one covered by something
// else (a fixed bar), and the number of key presses to reach each control.
//
// Flows 2, 3 and 4 reset the database (E2E_SEED_RESET, see flows/seed-reset.ts).

const OUT = 'e2e/screenshots/7-1';
const steps: { flow: string; step: string; tabs: number; notes: string[] }[] = [];

class Keyboard {
  constructor(
    readonly page: Page,
    readonly flow: string,
  ) {}

  /** What a keyboard user would notice about the focused element. */
  private async look(): Promise<string[]> {
    return this.page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el || el === document.body) return [];
      const name = `${el.tagName.toLowerCase()} "${(el.getAttribute('aria-label') ?? el.textContent ?? '').trim().slice(0, 30)}"`;
      const notes: string[] = [];
      const probe = document.body.appendChild(document.createElement('i'));
      probe.style.color = 'var(--accent)';
      const accent = getComputedStyle(probe).color;
      probe.remove();
      // The mark may be on the control or on the label or box around it.
      let marked = false;
      for (let e: HTMLElement | null = el, i = 0; e && i < 4; e = e.parentElement, i++) {
        const s = getComputedStyle(e);
        const focusStyle = e === el || e.matches(':focus-within');
        if (focusStyle && s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0)
          marked = true;
        if (focusStyle && e === el && s.boxShadow !== 'none') marked = true;
        // Text fields and selects show focus with an accent border (frontend.md).
        if (focusStyle && parseFloat(s.borderTopWidth) > 0 && s.borderTopColor === accent)
          marked = true;
      }
      const next = el.nextElementSibling;
      if (next && getComputedStyle(next).outlineStyle !== 'none') marked = true;
      if (!marked) notes.push(`no focus mark: ${name}`);
      const r = el.getBoundingClientRect();
      const x = r.left + r.width / 2;
      const y = r.top + r.height / 2;
      const hit = document.elementFromPoint(x, y);
      const label = el.closest('label');
      if (y < 0 || y > innerHeight) notes.push(`off screen: ${name}`);
      else if (hit && !el.contains(hit) && !hit.contains(el) && !label?.contains(hit))
        notes.push(`covered by ${hit.tagName.toLowerCase()}.${hit.className}: ${name}`);
      return notes;
    });
  }

  /** Presses Tab (or Shift+Tab) until the target has the focus. */
  async to(target: Locator, step: string, key: 'Tab' | 'Shift+Tab' = 'Tab') {
    await expect(target, step).toBeVisible();
    const notes = new Set<string>();
    for (let tabs = 0; tabs <= 150; tabs++) {
      if (await target.evaluate((el) => el === document.activeElement)) {
        // 7-2 C9: a fixed bar or a message never lies over what has the focus.
        expect(
          [...notes].filter((n) => n.startsWith('covered by')),
          step,
        ).toEqual([]);
        steps.push({ flow: this.flow, step, tabs, notes: [...notes] });
        return;
      }
      await this.page.keyboard.press(key);
      for (const n of await this.look()) notes.add(n);
    }
    throw new Error(`${this.flow}: ${step} was not reached with ${key}`);
  }

  async press(target: Locator, step: string, key: 'Enter' | 'Space' = 'Enter') {
    await this.to(target, step);
    await this.page.keyboard.press(key);
  }

  async type(target: Locator, step: string, text: string) {
    await this.to(target, step);
    await this.page.keyboard.press('ControlOrMeta+A');
    await this.page.keyboard.type(text);
  }

  async choose(target: Locator, step: string, label: string) {
    await this.to(target, step);
    await target.selectOption({ label });
  }

  /** Where the focus is after the page changed by itself. */
  async focusNow(step: string) {
    const look = () =>
      this.page.evaluate(() => {
        const el = document.activeElement;
        return !el || el === document.body
          ? 'body'
          : `${el.tagName.toLowerCase()} "${(el.textContent ?? '').trim().slice(0, 30)}"`;
      });
    // 7-2 C8: the heading gets the focus as soon as the page has read it.
    await expect.poll(look, step).not.toBe('body');
    const where = await look();
    steps.push({ flow: this.flow, step: `${step}: focus on ${where}`, tabs: 0, notes: [] });
  }

  async signIn(name: string, role: '使用者' | '主辦人' | '系統管理員') {
    await this.page.goto('/login');
    await this.type(this.page.getByLabel('名稱'), '登入：名稱', name);
    await this.choose(this.page.getByLabel('身分'), '登入：身分', role);
    await this.press(this.page.getByRole('link', { name: '假登入' }), '登入：假登入');
    await expect(this.page).toHaveURL(/\/$/);
  }
}

test.use({ viewport: { width: 1360, height: 900 } });
test.describe.configure({ mode: 'default' });

test.afterAll(() => {
  mkdirSync(OUT, { recursive: true });
  writeFileSync(`${OUT}/keyboard.json`, JSON.stringify(steps, null, 2));
  for (const s of steps) {
    console.log(
      `${s.flow} · ${s.step} · Tab ×${s.tabs}${s.notes.map((n) => `\n    ${n}`).join('')}`,
    );
  }
});

const origin = (baseURL: string | undefined) => new URL(baseURL ?? 'http://localhost:4200').origin;

test('flow 1 by keyboard', async ({ page, browser, baseURL }) => {
  test.setTimeout(180_000);
  const run = Date.now().toString(36);
  const context = await browser.newContext({ baseURL });
  const organizer = await context.newPage();
  await organizer.goto(`/auth/dev/login?name=organizer1&role=organizer&redirect=/`);
  const rpc = async (method: string, data: unknown) => {
    const res = await organizer.request.post(`/api/buygo.v1.GroupBuyService/${method}`, {
      headers: { Origin: origin(baseURL), 'Content-Type': 'application/json' },
      data,
    });
    expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
    return res.json();
  };
  const id = (
    await rpc('CreateGroupBuy', {
      settings: {
        title: `鍵盤流程 ${run}`,
        deadline: new Date(Date.now() + 15 * 24 * 60 * 60 * 1000).toISOString(),
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
        noticeText: '價格已含代購費與海外運費。',
        payment: { cashEnabled: true, transferEnabled: true, transferInstructions: '玉山銀行' },
        pickupOptions: [
          { type: 'PICKUP_TYPE_SELF', fee: 0 },
          { type: 'PICKUP_TYPE_STORE', fee: 60 },
        ],
      },
    })
  ).groupBuy.id as string;
  await rpc('AddProduct', {
    groupBuyId: id,
    product: {
      name: '白色戀人',
      priceOriginal: '1490',
      specs: [{ name: '白巧克力' }, { name: '黑巧克力' }],
    },
  });
  await rpc('UpdateGroupBuyStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  await context.close();

  const kb = new Keyboard(page, '流程 1');
  await kb.signIn(`kb1-${run}`, '使用者');
  await page.goto(`/g/${id}`);
  await kb.press(page.getByRole('button', { name: '增加 黑巧克力' }), '增加數量', 'Space');
  await page.keyboard.press('Space');
  await expect(page.getByRole('textbox', { name: '黑巧克力 數量', exact: true })).toHaveValue('2');
  await kb.press(
    page.getByRole('button', { name: '下一步：注意事項' }).filter({ visible: true }),
    '下一步',
  );
  await expect(page).toHaveURL(/\/notice$/);
  await kb.focusNow('進入注意事項');
  await kb.press(
    page.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' }),
    '同意注意事項',
    'Space',
  );
  await kb.press(page.getByRole('button', { name: '同意並繼續' }), '同意並繼續');
  await expect(page).toHaveURL(/\/checkout$/);
  await kb.focusNow('進入取貨與聯絡');
  await kb.press(page.getByRole('radio', { name: /自取/ }), '選自取', 'Space');
  await kb.choose(page.getByLabel('聯絡方式'), '聯絡方式', 'LINE');
  await kb.type(page.getByLabel('ID', { exact: true }), 'ID', 'kb1');
  await kb.press(page.getByRole('button', { name: '確認訂單內容' }), '確認訂單內容');
  await expect(page).toHaveURL(/\/confirm$/);
  await kb.focusNow('進入確認送出');
  await kb.press(page.getByRole('button', { name: '送出訂單' }), '送出訂單');
  await expect(page).toHaveURL(/\/order$/);
  await kb.focusNow('進入我的訂單');
  await kb.press(page.getByRole('link', { name: '回報付款' }), '回報付款');
  await expect(page).toHaveURL(/\/order\/pay$/);
  await kb.type(page.getByLabel('你的轉帳帳號後五碼'), '後五碼', '40217');
  await kb.press(page.getByRole('button', { name: '送出，等待確認' }), '送出付款');
  await expect(page).toHaveURL(/\/order$/);
  await expect(page.getByTestId('payment')).toContainText('待確認');
});

test('flow 2 by keyboard', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const kb = new Keyboard(page, '流程 2');
  await kb.signIn('organizer1', '主辦人');
  const id = await openGroupBuyId(page.request, origin(baseURL));
  await page.goto(`/manage/g/${id}/progress`);
  await kb.press(page.getByTestId('batch-link'), '整批推進');
  await expect(page).toHaveURL(/\/batch$/);
  await kb.focusNow('進入整批推進');
  await kb.choose(page.getByTestId('batch-from'), '目前狀態', await labelOf(page, '下單完成'));
  await kb.choose(page.getByTestId('batch-to'), '改為', '海外抵達');
  const spec = page.locator('tbody[data-spec]').filter({ hasText: '白巧克力' });
  await kb.type(spec.locator('input.qty'), '到貨數量', '1');
  await expect(spec).toContainText('只到 1 件');
  await kb.press(page.getByTestId('batch-confirm'), '確認推進');
  await expect(page).toHaveURL(/\/progress$/);
  await kb.focusNow('回到到貨進度');
});

/** The option of 目前狀態 carries a count after its name. */
async function labelOf(page: Page, status: string) {
  const option = page.getByTestId('batch-from').locator('option', { hasText: status });
  return (await option.innerText()).trim();
}

test('flow 3 by keyboard', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const kb = new Keyboard(page, '流程 3');
  await kb.signIn('organizer1', '主辦人');
  const id = await openGroupBuyId(page.request, origin(baseURL));
  await page.goto(`/manage/g/${id}/orders`);
  const row = page.getByTestId('orders-table').locator('tbody tr', { hasText: 'user3' });
  await kb.press(row.getByRole('link', { name: '出貨' }), '出貨');
  await expect(page.getByTestId('deliver-title')).toHaveText('交給user3');
  await kb.focusNow('進入出貨');
  await kb.press(page.getByTestId('deliver-submit'), '標記發送完成');
  await kb.focusNow('出貨完成');
  await kb.press(page.getByRole('link', { name: /^下一位：user4/ }), '下一位');
  await expect(page.getByTestId('deliver-title')).toHaveText('交給user4');
  await kb.focusNow('換到下一位');
  await kb.press(page.getByTestId('deliver-submit'), '標記發送完成（下一位）');
  await kb.press(page.getByRole('link', { name: '回訂單列表' }), '回訂單列表');
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/orders$`));
});

test('flow 4 by keyboard', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const kb = new Keyboard(page, '流程 4');
  await kb.signIn('user4', '使用者');
  const id = await openEventId(page.request, origin(baseURL));
  await page.goto(`/e/${id}`);
  const item = (name: string) => page.getByTestId('event-item').filter({ hasText: name });
  await kb.press(item('入場').getByRole('button', { name: '增加 入場' }), '增加入場', 'Space');
  await kb.press(item('午餐便當').getByRole('checkbox', { name: /午餐便當/ }), '勾便當', 'Space');
  await expect(page.getByTestId('payable')).toHaveText('NT$400');
  await kb.choose(page.getByLabel('聯絡方式'), '聯絡方式', 'LINE');
  await kb.type(page.getByRole('textbox', { name: 'ID', exact: true }), 'ID', 'user4_line');
  await kb.press(page.getByRole('button', { name: '報名', exact: true }), '報名');
  await expect(page.getByTestId('registered')).toContainText('你已報名');
  await kb.focusNow('報名之後');
  // The QR dialog opens, holds the focus, closes with Esc and gives it back.
  const qr = page.getByRole('button', { name: '報到 QR' });
  await qr.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  for (let i = 0; i < 6; i++) {
    await page.keyboard.press('Tab');
    expect(await dialog.evaluate((d) => d.contains(document.activeElement))).toBe(true);
  }
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(qr).toBeFocused();
});

test('flow 5 by keyboard', async ({ browser, baseURL }) => {
  test.setTimeout(180_000);
  const run = Date.now().toString(36);
  const name = `kb5-${run}`;
  const viewport = { width: 1360, height: 900 };
  const plain = await (await browser.newContext({ baseURL, viewport })).newPage();
  await new Keyboard(plain, '流程 5').signIn(name, '使用者');

  const page = await (await browser.newContext({ baseURL, viewport })).newPage();
  const kb = new Keyboard(page, '流程 5');
  await kb.signIn(`kb5-admin-${run}`, '系統管理員');
  await kb.press(
    page.getByRole('navigation', { name: '主選單' }).getByRole('link', { name: '系統管理' }),
    '系統管理',
  );
  await expect(page).toHaveURL(/\/admin\/users$/);
  await kb.focusNow('進入使用者');
  await kb.type(page.getByLabel('搜尋使用者'), '搜尋', name);
  const row = page.getByTestId(`user-${name}`);
  await expect(page.getByTestId(/^user-/)).toHaveCount(1);
  const suspend = row.getByRole('button', { name: `停權：${name}` });
  await kb.press(suspend, '停權');
  await expect(page.getByRole('dialog')).toBeVisible();
  await kb.focusNow('停權的確認對話框');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(suspend).toBeFocused();
  await page.keyboard.press('Enter');
  await kb.press(
    page.getByRole('dialog').getByRole('button', { name: '停權', exact: true }),
    '確認停權',
  );
  await expect(row).toContainText('已停權');
  await kb.focusNow('停權之後');

  // The suspended person: signing out and in again by keyboard is refused.
  await plain.goto('/login');
  const blocked = new Keyboard(plain, '流程 5');
  await blocked.type(plain.getByLabel('名稱'), '停權後登入：名稱', name);
  await blocked.choose(plain.getByLabel('身分'), '停權後登入：身分', '使用者');
  await blocked.press(plain.getByRole('link', { name: '假登入' }), '停權後登入');
  await expect(plain.locator('ui-alert')).toContainText('已被停權');
  await plain.context().close();
  await page.context().close();
});
