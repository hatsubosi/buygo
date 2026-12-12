import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 6-5: the sysadmin's template page, /admin/templates.
// At 390 and 1360 width, everything through the screens:
//   a sysadmin makes one 匯率進位模板 and one 規格模板 (stamped names; a wrong
//   form shows its errors at the fields first) and finds both in their lists;
//   an organizer (dev login) with a group buy opens its settings page, finds the
//   rate template in 套用模板, applies it and sees rate, currency and rounding
//   filled in; opens the products page and finds the spec template in 套用規格
//   模板, applies it and sees the spec names in order; the sysadmin edits both
//   (prefilled) and the organizer sees the new values; the sysadmin deletes
//   both through the confirm dialog (取消 first) and the organizer no longer
//   finds them; the organizer is sent home from /admin/templates. axe on the
//   page, the forms and the confirm dialog.
// Another test checks the layout at 768 (the sections side by side) and 767
// (stacked), with long names, and that nothing overflows or is clipped.
// Other templates exist: the script only reads and deletes its own, found by
// the stamp in their names, also when it fails. RPCs are used only to read back
// and to make the group buy and the long-name templates.
// Screenshots go to e2e/screenshots/6-5-*.png.
// Needs APP_ENV=development and BUYGO_DEV_LOGIN=true.

const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;

type Row = { id: string; name: string };

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.GroupBuyService/${path}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function listRates(request: APIRequestContext, origin: string): Promise<Row[]> {
  return ((await rpc(request, origin, 'ListRateRoundingTemplates', {})).templates ?? []) as Row[];
}

async function listSpecs(request: APIRequestContext, origin: string): Promise<Row[]> {
  return ((await rpc(request, origin, 'ListSpecTemplates', {})).templates ?? []) as Row[];
}

/** Deletes only the templates whose name carries this run's stamp. */
async function deleteMine(request: APIRequestContext, origin: string, stamp: string) {
  for (const t of await listRates(request, origin)) {
    if (t.name.includes(stamp))
      await rpc(request, origin, 'DeleteRateRoundingTemplate', { id: t.id });
  }
  for (const t of await listSpecs(request, origin)) {
    if (t.name.includes(stamp)) await rpc(request, origin, 'DeleteSpecTemplate', { id: t.id });
  }
}

async function signIn(page: Page, name: string, role: string) {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function noSideScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

/** Every visible element of each section lies inside it, and no section scrolls. */
async function nothingClipped(page: Page) {
  const bad = await page.evaluate(() => {
    const out: string[] = [];
    for (const sec of Array.from(document.querySelectorAll<HTMLElement>('[data-section]'))) {
      const box = sec.getBoundingClientRect();
      if (sec.scrollWidth > sec.clientWidth + 0.5) out.push(`${sec.dataset['section']} scrolls`);
      for (const el of Array.from(sec.querySelectorAll<HTMLElement>('*'))) {
        const r = el.getBoundingClientRect();
        if (r.width <= 1 || r.height <= 1) continue; // the screen-reader-only header cells
        if (r.right > box.right + 0.5 || r.left < box.left - 0.5) {
          out.push(
            `${sec.dataset['section']}: ${el.tagName.toLowerCase()} ${el.className} sticks out`,
          );
        }
      }
    }
    return out;
  });
  expect(bad).toEqual([]);
}

test('6-5 template management', async ({ page, browser, baseURL }) => {
  test.setTimeout(300_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = `${Date.now()}`;
  await signIn(page, `模板管理員-${run}`, 'sysadmin');
  const organizerContext = await browser.newContext({ baseURL });
  const organizer = await organizerContext.newPage();
  await signIn(organizer, `模板主辦人-${run}`, 'organizer');

  try {
    for (const [width, height] of WIDTHS) {
      const stamp = `6-5-${run}-${width}`;
      const rateName = `${stamp} 韓國代購`;
      const specName = `${stamp} 衣服尺寸`;
      const shot = (name: string, target: Page | Locator = page) =>
        target.screenshot({ path: `e2e/screenshots/6-5-${name}-${width}.png` });

      await page.setViewportSize({ width, height });
      await organizer.setViewportSize({ width, height });

      const rateSection = page.locator('[data-section="rate"]');
      const specSection = page.locator('[data-section="spec"]');
      const rateRow = (name: string) =>
        rateSection.locator('tr[data-template]').filter({ hasText: name });
      const specRow = (name: string) =>
        specSection.locator('li[data-template]').filter({ hasText: name });
      const toast = (text: string) => page.getByText(text, { exact: true });
      const form = (title: string) => page.getByRole('dialog', { name: title });

      // ---- the page, its heading and tab bar
      await page.goto('/admin/templates');
      await expect(page.getByRole('heading', { level: 1, name: '系統管理' })).toBeVisible();
      const tabs = page.getByRole('navigation', { name: '系統管理分頁' });
      await expect(tabs.getByRole('link')).toHaveText([
        '使用者',
        '所有團購',
        '所有活動',
        '模板',
        '公告',
      ]);
      await expect(tabs.getByRole('link', { name: '模板' })).toHaveAttribute(
        'aria-current',
        'page',
      );
      await expect(rateSection.getByRole('heading', { name: '匯率進位模板' })).toBeVisible();
      await expect(specSection.getByRole('heading', { name: '規格模板' })).toBeVisible();
      await expect(rateSection.locator('tr[data-template], ui-empty').first()).toBeVisible();
      await expect(specSection.locator('li[data-template], ui-empty').first()).toBeVisible();
      await noSideScroll(page);
      await nothingClipped(page);
      expect(await seriousViolations(page)).toEqual([]);
      await shot('page-seed', page);

      // ---- a rate template: the wrong form first, errors at the fields
      await page.getByRole('button', { name: '新增匯率進位模板' }).click();
      const rate = form('新增匯率進位模板');
      await expect(rate).toBeVisible();
      await expect(rate.getByLabel('名稱', { exact: true })).toBeFocused();
      await rate.getByLabel('來源幣別').fill('krw');
      await rate.getByRole('button', { name: '新增', exact: true }).click();
      await expect(rate).toContainText('請填寫名稱');
      await expect(rate).toContainText('請填三個大寫英文字母');
      await expect(rate).toContainText('請填寫匯率');
      await expect(rate.getByLabel('名稱', { exact: true })).toBeFocused();
      await rate.getByLabel('名稱', { exact: true }).fill('代'.repeat(51));
      await rate.getByLabel('匯率', { exact: true }).fill('0.0270');
      await rate.getByLabel('來源幣別').fill('KRW');
      await rate.getByRole('button', { name: '新增', exact: true }).click();
      await expect(rate).toContainText('名稱最多 50 字');
      await expect(rate.getByLabel('匯率', { exact: true })).toHaveValue('0.0270');
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-rate-errors', page);
      // The right one.
      await rate.getByLabel('名稱', { exact: true }).fill(`  ${rateName}  `);
      await rate.getByLabel('進位方式').selectOption({ label: '四捨五入' });
      await rate.getByLabel('進位位數').selectOption({ label: '十位' });
      await shot('form-rate', page);
      await rate.getByRole('button', { name: '新增', exact: true }).click();
      await expect(toast('已新增')).toBeVisible();
      await expect(rate).toHaveCount(0);
      const created = rateRow(rateName);
      await expect(created).toBeVisible();
      await expect(created.locator('th')).toHaveText(rateName); // trimmed
      await expect(created).toContainText('KRW');
      await expect(created).toContainText('四捨五入到十位');
      const shownRate = (await created.locator('td[data-label="匯率"]').innerText()).trim();
      expect(shownRate).toMatch(/^0\.027/);
      expect(
        (await listRates(page.request, origin)).filter((t) => t.name === rateName),
      ).toHaveLength(1);

      // ---- a spec template
      await page.getByRole('button', { name: '新增規格模板' }).click();
      const spec = form('新增規格模板');
      await expect(spec).toBeVisible();
      await expect(spec).toContainText('一行一個');
      await spec.getByLabel('名稱', { exact: true }).fill(specName);
      await spec.getByLabel('規格名稱').fill('S\n M \n\n S');
      await spec.getByRole('button', { name: '新增', exact: true }).click();
      await expect(spec).toContainText('規格名稱「S」重複了');
      await expect(spec.getByLabel('規格名稱')).toBeFocused();
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-spec-errors', page);
      await spec.getByLabel('規格名稱').fill('XS\n S \n\n M\nL');
      await spec.getByRole('button', { name: '新增', exact: true }).click();
      await expect(toast('已新增')).toBeVisible();
      await expect(spec).toHaveCount(0);
      await expect(specRow(specName).locator('.chip')).toHaveText(['XS', 'S', 'M', 'L']);
      await noSideScroll(page);
      await nothingClipped(page);
      expect(await seriousViolations(page)).toEqual([]);
      await shot('page-created', page);
      await page.screenshot({ path: `e2e/screenshots/6-5-list-${width}.png`, fullPage: true });

      // ---- the organizer applies the rate template on the settings page
      const gbId = (
        await rpc(organizer.request, origin, 'CreateGroupBuy', {
          settings: {
            title: `${stamp} 團購`,
            sourceCurrency: 'JPY',
            exchangeRate: '0.215',
            rounding: { method: 'ROUNDING_METHOD_CEIL', digit: 0 },
            payment: { cashEnabled: true },
            pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
          },
        })
      ).groupBuy.id as string;
      const gotoSettings = async () => {
        await organizer.goto(`/manage/g/${gbId}/settings`);
        await expect(organizer.getByLabel('報價匯率')).toHaveValue('0.215');
      };
      await gotoSettings();
      await expect(organizer.getByLabel('來源幣別')).toHaveValue('JPY');
      await organizer.getByRole('button', { name: '套用匯率進位模板' }).click();
      const apply = organizer.getByRole('dialog', { name: '套用匯率進位模板' });
      await expect(apply).toBeVisible();
      const radio = apply.getByRole('radio', { name: new RegExp(rateName) });
      await expect(radio).toHaveCount(1);
      await expect(apply).toContainText(`KRW · 匯率 ${shownRate} · 四捨五入到十位`);
      await radio.check();
      await apply.getByRole('button', { name: '套用', exact: true }).click();
      await expect(apply).toHaveCount(0);
      await expect(organizer.getByLabel('來源幣別')).toHaveValue('KRW');
      await expect(organizer.getByLabel('報價匯率')).toHaveValue(shownRate);
      expect(
        await organizer
          .getByLabel('進位方式')
          .evaluate((s: HTMLSelectElement) => s.selectedOptions[0].text),
      ).toBe('四捨五入');
      expect(
        await organizer
          .getByLabel('進位到')
          .evaluate((s: HTMLSelectElement) => s.selectedOptions[0].text),
      ).toBe('十位');
      await shot('organizer-settings-applied', organizer);

      // ---- and the spec template on the products page
      await organizer.goto(`/manage/g/${gbId}/products`);
      await organizer.getByRole('button', { name: '新增商品' }).click();
      const editor = organizer.getByRole('dialog', { name: '新增商品' });
      await expect(editor).toBeVisible();
      await editor.getByRole('button', { name: '套用規格模板' }).click();
      const applySpec = organizer.getByRole('dialog', { name: '套用規格模板' });
      const specRadio = applySpec.getByRole('radio', { name: new RegExp(specName) });
      await expect(specRadio).toHaveCount(1);
      await specRadio.check();
      await applySpec.getByRole('button', { name: '套用', exact: true }).click();
      const specInputs = organizer
        .getByRole('dialog', { name: '新增商品' })
        .locator('.spec__name input');
      await expect(specInputs).toHaveCount(4);
      expect(
        await specInputs.evaluateAll((l) => l.map((i) => (i as HTMLInputElement).value)),
      ).toEqual(['XS', 'S', 'M', 'L']);
      await shot('organizer-products-applied', organizer);
      await organizer.getByRole('dialog').getByRole('button', { name: '取消' }).click();

      // ---- edit both: prefilled, the new values reach the organizer
      await page.goto('/admin/templates');
      await page.getByRole('button', { name: `編輯：${rateName}` }).click();
      const editRate = form('編輯匯率進位模板');
      await expect(editRate.getByLabel('名稱', { exact: true })).toHaveValue(rateName);
      await expect(editRate.getByLabel('來源幣別')).toHaveValue('KRW');
      await expect(editRate.getByLabel('匯率', { exact: true })).toHaveValue(shownRate);
      expect(
        await editRate
          .getByLabel('進位方式')
          .evaluate((s: HTMLSelectElement) => s.selectedOptions[0].text),
      ).toBe('四捨五入');
      expect(
        await editRate
          .getByLabel('進位位數')
          .evaluate((s: HTMLSelectElement) => s.selectedOptions[0].text),
      ).toBe('十位');
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-rate-edit', page);
      await editRate.getByLabel('匯率', { exact: true }).fill('0.0280');
      await editRate.getByLabel('進位方式').selectOption({ label: '無條件進位' });
      await editRate.getByRole('button', { name: '儲存', exact: true }).click();
      await expect(toast('已儲存')).toBeVisible();
      await expect(editRate).toHaveCount(0);
      await expect(rateRow(rateName)).toContainText('無條件進位到十位');
      await expect(rateRow(rateName).locator('td[data-label="匯率"]')).toHaveText(/^0\.028/);

      await page.getByRole('button', { name: `編輯：${specName}` }).click();
      const editSpec = form('編輯規格模板');
      await expect(editSpec.getByLabel('名稱', { exact: true })).toHaveValue(specName);
      await expect(editSpec.getByLabel('規格名稱')).toHaveValue('XS\nS\nM\nL');
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-spec-edit', page);
      await editSpec.getByLabel('規格名稱').fill('L\nM\nS\nXS\nXXL');
      await editSpec.getByRole('button', { name: '儲存', exact: true }).click();
      await expect(toast('已儲存')).toBeVisible();
      await expect(specRow(specName).locator('.chip')).toHaveText(['L', 'M', 'S', 'XS', 'XXL']);

      await organizer.goto(`/manage/g/${gbId}/settings`);
      await organizer.getByRole('button', { name: '套用匯率進位模板' }).click();
      const again = organizer.getByRole('dialog', { name: '套用匯率進位模板' });
      await expect(again).toContainText(rateName);
      await expect(again).toContainText(/無條件進位到十位/);
      await expect(again).toContainText(/0\.028/);
      await again.getByRole('button', { name: '取消' }).click();
      await organizer.goto(`/manage/g/${gbId}/products`);
      await organizer.getByRole('button', { name: '新增商品' }).click();
      await organizer.getByRole('dialog').getByRole('button', { name: '套用規格模板' }).click();
      const specAgain = organizer.getByRole('dialog', { name: '套用規格模板' });
      await specAgain.getByRole('radio', { name: new RegExp(specName) }).check();
      await specAgain.getByRole('button', { name: '套用', exact: true }).click();
      await expect(organizer.getByRole('dialog').locator('.spec__name input')).toHaveCount(5);
      await organizer.getByRole('dialog').getByRole('button', { name: '取消' }).click();

      // ---- delete: 取消 first, then the rate template, then the spec template
      await page.goto('/admin/templates');
      await page.getByRole('button', { name: `刪除：${rateName}` }).click();
      const confirm = page.getByRole('dialog', { name: '刪除這個模板？' });
      await expect(confirm).toBeVisible();
      await expect(confirm).toContainText('無法復原');
      await expect(confirm).toContainText('已經套用這個模板的團購不受影響');
      await expect(confirm.getByRole('button', { name: '取消' })).toBeFocused();
      expect(await seriousViolations(page)).toEqual([]);
      await shot('confirm-delete', page);
      await confirm.getByRole('button', { name: '取消' }).click();
      await expect(confirm).toHaveCount(0);
      await expect(rateRow(rateName)).toBeVisible();
      expect((await listRates(page.request, origin)).some((t) => t.name === rateName)).toBe(true);
      await page.getByRole('button', { name: `刪除：${rateName}` }).click();
      await confirm.getByRole('button', { name: '刪除', exact: true }).click();
      await expect(toast('已刪除')).toBeVisible();
      await expect(rateRow(rateName)).toHaveCount(0);
      expect((await listRates(page.request, origin)).some((t) => t.name === rateName)).toBe(false);

      await page.getByRole('button', { name: `刪除：${specName}` }).click();
      await expect(confirm).toContainText('已經套用這個模板的商品不受影響');
      await confirm.getByRole('button', { name: '刪除', exact: true }).click();
      await expect(specRow(specName)).toHaveCount(0);
      expect((await listSpecs(page.request, origin)).some((t) => t.name === specName)).toBe(false);

      // The organizer's group buy keeps what it applied; the dialogs no longer list them.
      await organizer.goto(`/manage/g/${gbId}/settings`);
      await organizer.getByRole('button', { name: '套用匯率進位模板' }).click();
      const gone = organizer.getByRole('dialog', { name: '套用匯率進位模板' });
      await expect(gone.getByRole('button', { name: '取消' })).toBeVisible();
      await expect(gone).not.toContainText(rateName);
      await gone.getByRole('button', { name: '取消' }).click();

      // ---- the page is for sysadmins only
      await organizer.goto('/admin/templates');
      await expect(organizer).toHaveURL(/\/$/);
      await expect(organizer.getByRole('heading', { name: '系統管理' })).toHaveCount(0);
      await deleteMine(page.request, origin, stamp);
    }
  } finally {
    await deleteMine(page.request, origin, `6-5-${run}`);
    await organizerContext.close();
  }
});

test('6-5 layout at 768 and 767', async ({ page, baseURL }) => {
  test.setTimeout(120_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = `${Date.now()}`;
  const stamp = `6-5-${run}-layout`;
  await signIn(page, `模板版面-${run}`, 'sysadmin');
  try {
    // Long names and many long spec names: the worst a half has to hold.
    const long = (c: string) => c.repeat(50);
    await rpc(page.request, origin, 'CreateRateRoundingTemplate', {
      template: {
        name: `${stamp}${long('長').slice(stamp.length)}`.slice(0, 50),
        sourceCurrency: 'JPY',
        exchangeRate: '999999.999999',
        rounding: { method: 'ROUNDING_METHOD_FLOOR', digit: 2 },
      },
    });
    await rpc(page.request, origin, 'CreateRateRoundingTemplate', {
      template: {
        name: `${stamp} 短`,
        sourceCurrency: 'USD',
        exchangeRate: '31.5',
        rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 0 },
      },
    });
    await rpc(page.request, origin, 'CreateSpecTemplate', {
      template: {
        name: `${stamp}${'名'.repeat(50)}`.slice(0, 50),
        specNames: [long('規'), ...Array.from({ length: 24 }, (_, i) => `規格${i + 1}`)],
      },
    });

    for (const [width, sideBySide] of [
      [768, true],
      [767, false],
      [900, true],
      [1360, true],
    ] as const) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/admin/templates');
      const rate = page.locator('[data-section="rate"]');
      const spec = page.locator('[data-section="spec"]');
      await expect(rate.locator('tr[data-template]').first()).toBeVisible();
      await expect(spec.locator('li[data-template]').first()).toBeVisible();
      await expect(rate).toContainText(stamp);
      const a = (await rate.boundingBox())!;
      const b = (await spec.boundingBox())!;
      if (sideBySide) {
        expect(a.x + a.width, `${width}: rate is left of spec`).toBeLessThanOrEqual(b.x + 0.5);
        expect(Math.abs(a.y - b.y), `${width}: same top`).toBeLessThan(2);
      } else {
        expect(b.y, `${width}: spec is below rate`).toBeGreaterThanOrEqual(a.y + a.height - 0.5);
        expect(Math.abs(a.x - b.x), `${width}: same left`).toBeLessThan(2);
      }
      await noSideScroll(page);
      await nothingClipped(page);
      expect(await seriousViolations(page), `${width}: axe`).toEqual([]);
      // Every button stays a 44px target.
      for (const box of await page
        .locator('[data-section] button')
        .evaluateAll((l) => l.map((x) => x.getBoundingClientRect().height))) {
        expect(box).toBeGreaterThanOrEqual(43.5);
      }
      await page.screenshot({
        path: `e2e/screenshots/6-5-layout-${width}.png`,
        fullPage: true,
      });
    }
  } finally {
    await deleteMine(page.request, origin, stamp);
  }
});
