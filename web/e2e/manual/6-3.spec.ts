import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 6-3: the sysadmin's announcement page, /admin/announcements.
// At 390 and 1360 width, everything through the screen:
//   publish one that shows at once (pinned) and one scheduled for tomorrow ->
//   the list says 顯示中 and 還沒開始, a guest's home page shows only the first;
//   edit one (prefilled, a time left alone keeps its exact timestamp) -> the
//   home page shows the new title; end one -> 已結束 and gone from the home page;
//   delete one through the confirm dialog (取消 first); an organizer and a
//   guest cannot open the page. axe on the page, the form and the dialog.
// Other announcements may exist: the script only reads and deletes the ones
// it made itself, found by the stamp in their titles, also when it fails.
// RPCs are used only to read back and to make the one announcement that needs
// a start time with seconds. Screenshots go to e2e/screenshots/6-3-*.png.
// Needs APP_ENV=development and BUYGO_DEV_LOGIN=true.

const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;
const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;

type Row = { id: string; title: string; startsAt?: string; endsAt?: string };

async function rpc(request: APIRequestContext, origin: string, method: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.UserService/${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function listAll(request: APIRequestContext, origin: string): Promise<Row[]> {
  const res = await rpc(request, origin, 'ListAnnouncements', {
    page: { limit: 200 },
    includeInactive: true,
  });
  return (res.announcements ?? []) as Row[];
}

/** Deletes only the announcements whose title carries this run's stamp. */
async function deleteMine(request: APIRequestContext, origin: string, stamp: string) {
  for (const a of await listAll(request, origin)) {
    if (a.title.includes(stamp)) await rpc(request, origin, 'DeleteAnnouncement', { id: a.id });
  }
}

async function signIn(page: Page, name: string, role: string) {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

/** 2026-12-13T10:00, the value of a datetime-local field, for `ms` in Taipei time. */
function taipeiInput(ms: number): string {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      timeZone: 'Asia/Taipei',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
    })
      .formatToParts(new Date(ms))
      .map((x) => [x.type, x.value]),
  );
  return `${p['year']}-${p['month']}-${p['day']}T${p['hour']}:${p['minute']}`;
}

async function noSideScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

/** Titles on a guest's home page, also those behind 全部公告. */
async function homeTitles(page: Page): Promise<string[]> {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  const section = page.getByRole('region', { name: '公告', exact: true });
  if ((await section.count()) === 0) return [];
  const all = page.getByRole('button', { name: /全部公告/ });
  if ((await all.count()) === 0) return section.getByRole('heading', { level: 2 }).allInnerTexts();
  await all.click();
  const dialog = page.getByRole('dialog', { name: '全部公告' });
  await expect(dialog).toBeVisible();
  const titles = await dialog.getByRole('heading', { level: 4 }).allInnerTexts();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  return titles;
}

test('6-3 announcement management', async ({ page, browser, baseURL }) => {
  test.setTimeout(300_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = `${Date.now()}`;
  await signIn(page, `公告管理員-${run}`, 'sysadmin');

  const guestContext = await browser.newContext({ baseURL });
  const guest = await guestContext.newPage();
  const organizerContext = await browser.newContext({ baseURL });
  const organizer = await organizerContext.newPage();

  try {
    for (const [width, height] of WIDTHS) {
      const phone = width < 768;
      const stamp = `6-3-${run}-${width}`;
      const shownTitle = `${stamp} 立即顯示`;
      const futureTitle = `${stamp} 明天開始`;
      const exactTitle = `${stamp} 精確時間`;
      const endTitle = `${stamp} 要結束的`;
      const shot = (name: string, target: Page | Locator = page) =>
        target.screenshot({ path: `e2e/screenshots/6-3-${name}-${width}.png` });

      await page.setViewportSize({ width, height });
      await guest.setViewportSize({ width, height });
      await organizer.setViewportSize({ width, height });

      const root = (): Locator =>
        phone ? page.getByRole('dialog') : page.getByRole('region', { name: '新增或編輯公告' });
      const row = (title: string) =>
        page.locator('tr[data-announcement]').filter({ hasText: title });
      const toast = (text: string) => page.getByText(text, { exact: true });

      /** 編輯 on a row; waits until the form shows it, so that typing is not overwritten. */
      async function openEdit(title: string) {
        await page.getByRole('button', { name: `編輯：${title}` }).click();
        await expect(root().getByRole('heading', { name: '編輯公告' })).toBeVisible();
        await expect(root().getByLabel('標題')).toHaveValue(title);
      }

      /** Opens the form for a new announcement (the button on phones, the panel on desktop). */
      async function openCreate() {
        if (phone) {
          await page.getByRole('button', { name: '新增公告' }).click();
          await expect(page.getByRole('dialog', { name: '新增公告' })).toBeVisible();
        } else {
          await expect(root().getByRole('heading', { name: '新增公告' })).toBeVisible();
        }
      }

      // ---- the page, its heading and tab bar
      await page.goto('/admin/announcements');
      await expect(page.getByRole('heading', { level: 1, name: '系統管理' })).toBeVisible();
      const tabs = page.getByRole('navigation', { name: '系統管理分頁' });
      await expect(tabs.getByRole('link')).toHaveText([
        '使用者',
        '所有團購',
        '所有活動',
        '模板',
        '公告',
      ]);
      await expect(tabs.getByRole('link', { name: '公告' })).toHaveAttribute(
        'aria-current',
        'page',
      );
      await expect(page.locator('tr[data-announcement], ui-empty').first()).toBeVisible();
      await noSideScroll(page);
      expect(await seriousViolations(page)).toEqual([]);

      // ---- publish one that shows at once, pinned
      await openCreate();
      if (phone) {
        await expect(page.getByRole('dialog').getByLabel('標題')).toBeFocused();
      }
      // The start defaults to the current minute.
      const defaultStart = await root().getByLabel('開始顯示').inputValue();
      expect(Math.abs(Date.parse(`${defaultStart}:00+08:00`) - Date.now())).toBeLessThan(
        3 * 60 * 1000,
      );
      await root().getByLabel('標題').fill(shownTitle);
      await root().getByLabel('內文').fill('第一行 <b>不是標記</b>\n第二行');
      await root().getByRole('checkbox', { name: '置頂' }).check();
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-create', phone ? page : root());
      await root().getByRole('button', { name: '發布', exact: true }).click();
      await expect(toast('已發布')).toBeVisible();
      if (phone) await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(row(shownTitle)).toContainText('顯示中');
      await expect(row(shownTitle)).toContainText('起 · 沒有結束時間');
      await expect(row(shownTitle)).toContainText('是');

      // ---- publish one that starts tomorrow
      await openCreate();
      await root().getByLabel('標題').fill(futureTitle);
      await root()
        .getByLabel('開始顯示')
        .fill(taipeiInput(Date.now() + DAY));
      await root()
        .getByLabel('結束顯示')
        .fill(taipeiInput(Date.now() + 2 * DAY));
      await root().getByRole('button', { name: '發布', exact: true }).click();
      await expect(toast('已發布')).toBeVisible();
      await expect(row(futureTitle)).toContainText('還沒開始');
      await expect(row(futureTitle)).toContainText('起 · 到');
      await expect(row(futureTitle)).toContainText('否');

      // ---- the form refuses a bad value at the field and sends nothing
      await openCreate();
      await root().getByLabel('標題').fill('   ');
      await root().getByRole('button', { name: '發布', exact: true }).click();
      await expect(root().getByText('請填寫標題')).toBeVisible();
      await expect(root().getByLabel('標題')).toBeFocused();
      await root().getByLabel('標題').fill(`${stamp} 結束早於開始`);
      await root()
        .getByLabel('結束顯示')
        .fill(taipeiInput(Date.now() - DAY));
      await root().getByRole('button', { name: '發布', exact: true }).click();
      await expect(root().getByText('結束時間要晚於開始時間')).toBeVisible();
      await expect(row(`${stamp} 結束早於開始`)).toHaveCount(0);
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-error', phone ? page : root());
      if (phone) {
        await page.keyboard.press('Escape');
        await expect(page.getByRole('dialog')).toHaveCount(0);
      } else {
        // Typed input is never lost silently: 編輯 on another row asks first.
        await page.getByRole('button', { name: `編輯：${futureTitle}` }).click();
        const ask = page.getByRole('dialog', { name: '放棄尚未儲存的內容？' });
        await expect(ask).toBeVisible();
        await ask.getByRole('button', { name: '取消' }).click();
        await expect(root().getByLabel('標題')).toHaveValue(`${stamp} 結束早於開始`);
      }

      // ---- the page as the list shows it
      await page.reload();
      await expect(row(shownTitle)).toBeVisible();
      await noSideScroll(page);
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({ path: `e2e/screenshots/6-3-list-${width}.png`, fullPage: true });

      // ---- a guest sees the first one and not the one that starts tomorrow
      const guestSees = await homeTitles(guest);
      expect(guestSees).toContain(shownTitle);
      expect(guestSees).not.toContain(futureTitle);

      // ---- edit: prefilled; a time left alone keeps its exact timestamp
      const startsAt = Date.now() - HOUR + 37_500; // 37.5 seconds into a minute
      const exactStart = new Date(startsAt).toISOString();
      await rpc(page.request, origin, 'CreateAnnouncement', {
        title: exactTitle,
        body: '原本的內文\n第二行',
        startsAt: exactStart,
      });
      await page.reload();
      await openEdit(exactTitle);
      await expect(root().getByLabel('內文')).toHaveValue('原本的內文\n第二行');
      await expect(root().getByLabel('開始顯示')).toHaveValue(taipeiInput(startsAt));
      await expect(root().getByLabel('結束顯示')).toHaveValue('');
      await expect(root().getByRole('checkbox', { name: '置頂' })).not.toBeChecked();
      expect(await seriousViolations(page)).toEqual([]);
      await shot('form-edit', phone ? page : root());
      const renamed = `${exactTitle} 改過`;
      await root().getByLabel('標題').fill(renamed);
      await root().getByRole('button', { name: '儲存', exact: true }).click();
      await expect(toast('已儲存')).toBeVisible();
      await expect(row(renamed)).toBeVisible();
      if (!phone) {
        await expect(root().getByRole('heading', { name: '新增公告' })).toBeVisible();
      }
      const saved = (await listAll(page.request, origin)).find((a) => a.title === renamed);
      expect(saved?.startsAt).toBe(exactStart);
      expect(saved?.endsAt).toBeUndefined();
      expect(await homeTitles(guest)).toContain(renamed);
      expect(await homeTitles(guest)).not.toContain(exactTitle);

      // ---- end one: it becomes 已結束 and leaves the home page
      await rpc(page.request, origin, 'CreateAnnouncement', {
        title: endTitle,
        startsAt: new Date(Date.now() - 2 * HOUR).toISOString(),
      });
      await page.reload();
      await expect(row(endTitle)).toContainText('顯示中');
      expect(await homeTitles(guest)).toContain(endTitle);
      await openEdit(endTitle);
      await root()
        .getByLabel('結束顯示')
        .fill(taipeiInput(Date.now() - HOUR));
      await root().getByRole('button', { name: '儲存', exact: true }).click();
      await expect(toast('已儲存')).toBeVisible();
      await expect(row(endTitle)).toContainText('已結束');
      expect(await homeTitles(guest)).not.toContain(endTitle);
      // Clearing the end brings it back (an update replaces every field).
      await openEdit(endTitle);
      await expect(root().getByLabel('結束顯示')).toHaveValue(taipeiInput(Date.now() - HOUR));
      await root().getByLabel('結束顯示').fill('');
      await root().getByRole('button', { name: '儲存', exact: true }).click();
      await expect(row(endTitle)).toContainText('顯示中');
      expect(await homeTitles(guest)).toContain(endTitle);

      // ---- delete one through the confirm dialog
      await page.goto('/admin/announcements');
      await page.getByRole('button', { name: `刪除：${futureTitle}` }).click();
      const confirm = page.getByRole('dialog', { name: '刪除這則公告？' });
      await expect(confirm).toBeVisible();
      await expect(confirm).toContainText('首頁');
      await expect(confirm).toContainText('無法復原');
      await expect(confirm.getByRole('button', { name: '取消' })).toBeFocused();
      expect(await seriousViolations(page)).toEqual([]);
      await shot('confirm-delete', page);
      await confirm.getByRole('button', { name: '取消' }).click();
      await expect(confirm).toHaveCount(0);
      await expect(row(futureTitle)).toBeVisible();
      expect((await listAll(page.request, origin)).some((a) => a.title === futureTitle)).toBe(true);
      await page.getByRole('button', { name: `刪除：${futureTitle}` }).click();
      await confirm.getByRole('button', { name: '刪除', exact: true }).click();
      await expect(toast('已刪除')).toBeVisible();
      await expect(row(futureTitle)).toHaveCount(0);
      expect((await listAll(page.request, origin)).some((a) => a.title === futureTitle)).toBe(
        false,
      );

      // ---- the page is for sysadmins only
      await signIn(organizer, `公告主辦人-${run}`, 'organizer');
      await organizer.goto('/admin/announcements');
      await expect(organizer).toHaveURL(/\/$/);
      await expect(organizer.getByRole('heading', { name: '系統管理' })).toHaveCount(0);
      await deleteMine(page.request, origin, stamp);
    }

    // The guest is sent to log in.
    await guest.goto('/admin/announcements');
    await expect(guest).toHaveURL(/\/login/);
  } finally {
    await deleteMine(page.request, origin, `6-3-${run}`);
    await guestContext.close();
    await organizerContext.close();
  }
});
