import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 6-6: the sysadmin's lists of every group buy and every event,
// /admin/group-buys and /admin/events. At 390 and 1360 width, an organizer
// makes four items through /auth/dev/login and the RPCs under stamped names:
// a group buy and an event left as drafts, and a group buy and an event
// archived after taking one order and one registration. Then:
//   a sysadmin sees the five tabs with 所有團購 or 所有活動 current; both
//   items of the organizer are listed with 草稿 or 已封存, the creator's name,
//   the count (0 for the draft, 1 for the archived) and today's date; a full name narrows the list to one row;
//   a search with no match shows the empty text and 清除搜尋 brings the list
//   back; 進入管理 opens /manage/g/<id> or /manage/e/<id> and the management
//   page shows that item's name; the current tab is inside the tab bar.
//   The organizer opening either route is sent to the home page.
// Also: no sideways page scroll, axe (seriousViolations) on both pages.
// Screenshots go to e2e/screenshots/6-6-*.png.
// Needs APP_ENV=development and BUYGO_DEV_LOGIN=true.

const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;
const DAY = 24 * 60 * 60 * 1000;
const HOUR = 60 * 60 * 1000;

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

/** 2026/12/12 in Taipei time. */
function taipeiToday(): string {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      timeZone: 'Asia/Taipei',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    })
      .formatToParts(new Date())
      .map((x) => [x.type, x.value]),
  );
  return `${p['year']}/${p['month']}/${p['day']}`;
}

async function noSideScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

/** The active tab lies inside the tab bar (0.5px tolerance for fractional widths). */
async function activeTabInBar(tabs: Locator) {
  const active = tabs.locator('a[aria-current="page"]');
  const box = await active.evaluate((e) => e.getBoundingClientRect().toJSON());
  const bar = await tabs.evaluate((e) => e.getBoundingClientRect().toJSON());
  expect(box.left).toBeGreaterThanOrEqual(bar.left - 0.5);
  expect(box.right).toBeLessThanOrEqual(bar.right + 0.5);
}

test('6-6 所有團購 and 所有活動', async ({ page, browser, baseURL }) => {
  test.setTimeout(300_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const run = `${Date.now()}`;
  const organizerContext = await browser.newContext({ baseURL });
  const organizerPage = await organizerContext.newPage();

  try {
    for (const [width, height] of WIDTHS) {
      const stamp = `6-6-${run}-${width}`;
      const organizer = `${stamp}-主辦人`;
      const draftGroup = `${stamp} 草稿團購`;
      const archivedGroup = `${stamp} 封存團購`;
      const draftEvent = `${stamp} 草稿活動`;
      const archivedEvent = `${stamp} 封存活動`;

      await page.setViewportSize({ width, height });
      await organizerPage.setViewportSize({ width, height });

      // ---- the organizer's four items: two drafts, two archived
      await signIn(organizerPage, organizer, 'organizer');
      const groupBody = (title: string) => ({
        settings: {
          title,
          sourceCurrency: 'JPY',
          exchangeRate: '0.22',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      });
      const draftGroupId = (
        await rpc(
          organizerPage.request,
          origin,
          'GroupBuyService/CreateGroupBuy',
          groupBody(draftGroup),
        )
      ).groupBuy.id as string;
      const archivedGroupId = (
        await rpc(
          organizerPage.request,
          origin,
          'GroupBuyService/CreateGroupBuy',
          groupBody(archivedGroup),
        )
      ).groupBuy.id as string;
      const product = (
        await rpc(organizerPage.request, origin, 'GroupBuyService/AddProduct', {
          groupBuyId: archivedGroupId,
          product: { name: '餅乾', priceOriginal: '100', specs: [{ name: '' }] },
        })
      ).product;
      await rpc(organizerPage.request, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
        id: archivedGroupId,
        status: 'LIFECYCLE_STATUS_OPEN',
      });
      await rpc(organizerPage.request, origin, 'GroupBuyService/SaveMyOrder', {
        groupBuyId: archivedGroupId,
        items: [{ specId: product.specs[0].id, quantity: 2 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
        pickup: { type: 'PICKUP_TYPE_SELF' },
      });
      await rpc(organizerPage.request, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
        id: archivedGroupId,
        status: 'LIFECYCLE_STATUS_ARCHIVED',
      });

      const start = Date.now() + 30 * DAY;
      const eventBody = (title: string) => ({
        settings: {
          title,
          startTime: new Date(start).toISOString(),
          endTime: new Date(start + 5 * HOUR).toISOString(),
          location: '台北市中山區',
          registrationDeadline: new Date(Date.now() + 28 * DAY).toISOString(),
          payment: { cashEnabled: true },
        },
        items: [{ name: '入場', price: 300, allowMultiple: true }],
        discounts: [],
      });
      const draftEventId = (
        await rpc(organizerPage.request, origin, 'EventService/CreateEvent', eventBody(draftEvent))
      ).event.id as string;
      const created = await rpc(
        organizerPage.request,
        origin,
        'EventService/CreateEvent',
        eventBody(archivedEvent),
      );
      const archivedEventId = created.event.id as string;
      await rpc(organizerPage.request, origin, 'EventService/UpdateEventStatus', {
        id: archivedEventId,
        status: 'LIFECYCLE_STATUS_OPEN',
      });
      await rpc(organizerPage.request, origin, 'EventService/SaveMyRegistration', {
        eventId: archivedEventId,
        items: [{ eventItemId: created.items[0].id, quantity: 2 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'line-id' },
      });
      await rpc(organizerPage.request, origin, 'EventService/UpdateEventStatus', {
        id: archivedEventId,
        status: 'LIFECYCLE_STATUS_ARCHIVED',
      });

      // ---- the sysadmin's list of group buys
      await signIn(page, `${stamp}-管理員`, 'sysadmin');
      const tabs = page.getByRole('navigation', { name: '系統管理分頁' });
      const rows = () => page.locator('tbody tr');
      const row = (name: string) => page.locator('tbody tr').filter({ hasText: name });
      const cell = (r: Locator, label: string) => r.locator(`td[data-label="${label}"]`);
      const search = page.getByRole('searchbox', { name: '搜尋團購' });

      await page.goto('/admin/group-buys');
      await expect(page.getByRole('heading', { level: 1, name: '系統管理' })).toBeVisible();
      await expect(tabs.getByRole('link')).toHaveText([
        '使用者',
        '所有團購',
        '所有活動',
        '模板',
        '公告',
      ]);
      await expect(tabs.getByRole('link', { name: '所有團購' })).toHaveAttribute(
        'aria-current',
        'page',
      );
      await expect(search).toHaveAttribute('placeholder', '搜尋團購名稱');
      await activeTabInBar(tabs);

      await search.fill(stamp);
      await expect(rows()).toHaveCount(2);
      await expect(page.getByText('顯示 2 筆，共 2 筆')).toBeVisible();
      const today = [taipeiToday()];
      await expect(cell(row(draftGroup), '狀態')).toHaveText('草稿');
      await expect(cell(row(archivedGroup), '狀態')).toHaveText('已封存');
      for (const name of [draftGroup, archivedGroup]) {
        await expect(cell(row(name), '創建者')).toHaveText(organizer);
      }
      await expect(cell(row(draftGroup), '訂單數')).toHaveText('0');
      await expect(cell(row(archivedGroup), '訂單數')).toHaveText('1');
      // The day may turn while the script runs.
      today.push(taipeiToday());
      for (const name of [draftGroup, archivedGroup]) {
        expect(today).toContain((await cell(row(name), '建立日期').innerText()).trim());
      }
      await noSideScroll(page);
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({
        path: `e2e/screenshots/6-6-group-buys-${width}.png`,
        fullPage: true,
      });

      // ---- a full name narrows the list to that one
      await search.fill(draftGroup);
      await expect(rows()).toHaveCount(1);
      await expect(row(archivedGroup)).toHaveCount(0);

      // ---- no match: the empty text and 清除搜尋 brings the list back
      await search.fill(`${stamp}-沒有`);
      await expect(page.getByText('沒有符合條件的團購')).toBeVisible();
      await expect(page.getByText('還沒有團購')).toHaveCount(0);
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({
        path: `e2e/screenshots/6-6-empty-search-${width}.png`,
        fullPage: true,
      });
      await page.getByRole('button', { name: '清除搜尋' }).click();
      await expect(search).toHaveValue('');
      await expect(page.getByText('沒有符合條件的團購')).toHaveCount(0);
      await expect(rows().first()).toBeVisible();

      // ---- 進入管理 goes to the group buy's management, which names it
      await search.fill(draftGroup);
      await expect(rows()).toHaveCount(1);
      await page.getByRole('link', { name: `進入管理：${draftGroup}` }).click();
      await expect(page).toHaveURL(new RegExp(`/manage/g/${draftGroupId}`));
      await expect(page.getByRole('heading', { level: 1, name: draftGroup })).toBeVisible();

      // ---- the sysadmin's list of events
      await page.goto('/admin/events');
      await expect(page.getByRole('heading', { level: 1, name: '系統管理' })).toBeVisible();
      await expect(tabs.getByRole('link')).toHaveText([
        '使用者',
        '所有團購',
        '所有活動',
        '模板',
        '公告',
      ]);
      await expect(tabs.getByRole('link', { name: '所有活動' })).toHaveAttribute(
        'aria-current',
        'page',
      );
      await activeTabInBar(tabs);
      const eventSearch = page.getByRole('searchbox', { name: '搜尋活動' });
      await expect(eventSearch).toHaveAttribute('placeholder', '搜尋活動名稱');
      await eventSearch.fill(stamp);
      await expect(rows()).toHaveCount(2);
      await expect(cell(row(draftEvent), '狀態')).toHaveText('草稿');
      await expect(cell(row(archivedEvent), '狀態')).toHaveText('已封存');
      await expect(cell(row(draftEvent), '報名數')).toHaveText('0');
      await expect(cell(row(archivedEvent), '報名數')).toHaveText('1');
      for (const name of [draftEvent, archivedEvent]) {
        await expect(cell(row(name), '創建者')).toHaveText(organizer);
        expect(today).toContain((await cell(row(name), '建立日期').innerText()).trim());
      }
      await noSideScroll(page);
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({ path: `e2e/screenshots/6-6-events-${width}.png`, fullPage: true });

      await eventSearch.fill(draftEvent);
      await expect(rows()).toHaveCount(1);
      await expect(row(archivedEvent)).toHaveCount(0);
      await eventSearch.fill(`${stamp}-沒有`);
      await expect(page.getByText('沒有符合條件的活動')).toBeVisible();
      await page.getByRole('button', { name: '清除搜尋' }).click();
      await expect(eventSearch).toHaveValue('');

      await eventSearch.fill(draftEvent);
      await expect(rows()).toHaveCount(1);
      await page.getByRole('link', { name: `進入管理：${draftEvent}` }).click();
      await expect(page).toHaveURL(new RegExp(`/manage/e/${draftEventId}`));
      await expect(page.getByRole('heading', { level: 1, name: draftEvent })).toBeVisible();

      // ---- the organizer is sent home from both routes
      for (const path of ['/admin/group-buys', '/admin/events']) {
        await organizerPage.goto(path);
        await expect(organizerPage).toHaveURL(/\/$/);
        await expect(organizerPage.getByRole('heading', { name: '系統管理' })).toHaveCount(0);
      }
    }
  } finally {
    await organizerContext.close();
  }
});
