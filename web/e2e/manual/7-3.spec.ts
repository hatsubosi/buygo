import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

import { seriousViolations } from '../a11y';

// Work item 7-3 (RG-15, PG-01). Two checks against the real API:
// 1. A member registered for an open, a closed and an archived event sees
//    「開放中 · 還有」「已截止」「已封存」 on /orders, and the page sends neither
//    ListEvents nor ListGroupBuys (the registration carries the event's status).
// 2. A group buy with 60 costs shows all 60 on its costs page (the wrapper reads
//    every page; the server pages 50 at a time by default).
// Screenshots at 390 and 1360 go to e2e/screenshots/7-3/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;

async function rpc(request: APIRequestContext, origin: string, path: string, body: unknown) {
  const service = path.includes('/') ? path : `EventService/${path}`;
  const res = await request.post(`/api/buygo.v1.${service}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${path}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string, role: string, redirect = '/') {
  const query = new URLSearchParams({ name, role, redirect });
  await page.goto(`/auth/dev/login?${query.toString()}`);
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  // Chrome cannot capture a page as tall as sixty cost cards on a phone.
  await page.setViewportSize({ width, height: Math.min(Math.max(height, full), 6000) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/7-3/${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

async function openEvent(request: APIRequestContext, origin: string, title: string) {
  const start = Date.now() + 30 * DAY;
  const id = (
    await rpc(request, origin, 'CreateEvent', {
      settings: {
        title,
        startTime: new Date(start).toISOString(),
        endTime: new Date(start + 3 * 60 * 60 * 1000).toISOString(),
        location: '台北市中山區 骰子工坊',
        registrationDeadline: new Date(Date.now() + 20 * DAY).toISOString(),
        allowModification: true,
        payment: { cashEnabled: true },
      },
      items: [{ name: '入場', price: 300, maxParticipants: 24 }],
    })
  ).event.id as string;
  await rpc(request, origin, 'UpdateEventStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  const items = (await rpc(request, origin, 'GetEvent', { id })).items as { id: string }[];
  return { id, itemId: items[0].id };
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`7-3 registration tags at ${width}px`, async ({ page, browser, baseURL }) => {
    test.setTimeout(120_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;
    const titles = {
      open: `開放中的聚會 ${stamp}`,
      closed: `已截止的聚會 ${stamp}`,
      archived: `已封存的聚會 ${stamp}`,
    };

    await signIn(page, `浩子-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const events = {
      open: await openEvent(page.request, origin, titles.open),
      closed: await openEvent(page.request, origin, titles.closed),
      archived: await openEvent(page.request, origin, titles.archived),
    };

    const context = await browser.newContext({ baseURL });
    const ming = await context.newPage();
    await ming.setViewportSize({ width, height });
    await signIn(ming, `小明-${stamp}`, 'user', '/');
    for (const ev of Object.values(events)) {
      await rpc(ming.request, origin, 'SaveMyRegistration', {
        eventId: ev.id,
        items: [{ eventItemId: ev.itemId, quantity: 1 }],
        contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'xiaoming' },
      });
    }
    await rpc(page.request, origin, 'UpdateEventStatus', {
      id: events.closed.id,
      status: 'LIFECYCLE_STATUS_CLOSED',
    });
    await rpc(page.request, origin, 'UpdateEventStatus', {
      id: events.archived.id,
      status: 'LIFECYCLE_STATUS_ARCHIVED',
    });

    const forbidden: string[] = [];
    ming.on('request', (r) => {
      if (/\/(ListEvents|ListGroupBuys)$/.test(new URL(r.url()).pathname)) forbidden.push(r.url());
    });
    await ming.goto('/orders');

    await expect(ming.getByRole('heading', { name: '活動 3' })).toBeVisible();
    const tagOf = (title: string) =>
      ming.locator('a.card', { hasText: title }).locator('.card__head ui-tag');
    await expect(tagOf(titles.archived)).toHaveText('已封存');
    await expect(tagOf(titles.closed)).toHaveText('已截止');
    await expect(tagOf(titles.open)).toContainText('開放中 · 還有');
    // An archived event no longer asks for payment; the amount stays (HM-02).
    const cardOf = (title: string) => ming.locator('a.card', { hasText: title });
    await expect(cardOf(titles.open)).toContainText('請付款');
    await expect(cardOf(titles.closed)).toContainText('請付款');
    await expect(cardOf(titles.archived)).not.toContainText('請付款');
    await expect(cardOf(titles.archived)).toContainText('應付');
    await ming.waitForLoadState('networkidle');
    expect(forbidden, 'the page asks for neither ListEvents nor ListGroupBuys').toEqual([]);
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'registration-tags', width, height);

    // GB-06: the registrant still opens the archived event and reports a payment.
    await cardOf(titles.archived).click();
    await expect(ming.getByTestId('registered')).toContainText('應付 NT$300');
    await expect(ming.getByText('活動已封存，無法修改或取消報名')).toBeVisible();
    expect(await seriousViolations(ming)).toEqual([]);
    await shot(ming, 'archived-event', width, height);
    await ming.getByRole('link', { name: '回報付款' }).click();
    await ming.getByRole('button', { name: '送出' }).click();
    await expect(ming.getByTestId('registered')).toContainText('再回報一筆');
    // Someone who did not register still gets nothing.
    const guest = await (await browser.newContext({ baseURL })).newPage();
    await guest.goto(`/e/${events.archived.id}`);
    await expect(guest.getByText('找不到這個活動')).toBeVisible();
    await guest.context().close();
    await context.close();
  });

  test(`7-3 sixty costs at ${width}px`, async ({ page, baseURL }) => {
    test.setTimeout(180_000);
    const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
    const stamp = `${width}-${Date.now()}`;

    await signIn(page, `浩子費用-${stamp}`, 'organizer');
    await expect(page).toHaveURL(/\/$/);
    const gb = 'GroupBuyService';
    const id = (
      await rpc(page.request, origin, `${gb}/CreateGroupBuy`, {
        settings: {
          title: `六十筆費用 ${stamp}`,
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: { cashEnabled: true },
          pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
        },
      })
    ).groupBuy.id as string;
    // Created one after the other: the list's order is by creation time.
    for (let i = 1; i <= 60; i++) {
      await rpc(page.request, origin, `${gb}/AddCost`, {
        groupBuyId: id,
        cost: {
          kind: 'COST_KIND_OTHER',
          name: `費用 ${String(i).padStart(2, '0')}`,
          amount: '10',
          currency: 'TWD',
        },
      });
    }
    // The server pages 50 by default, so a client that asked once would show 50.
    const first = await rpc(page.request, origin, `${gb}/ListCosts`, { groupBuyId: id });
    expect(first.costs).toHaveLength(50);
    expect(first.pageInfo.total).toBe(60);

    await page.setViewportSize({ width, height });
    await page.goto(`/manage/g/${id}/costs`);
    const rows = page.getByTestId('costs-table').locator('tbody tr[data-cost]');
    await expect(rows).toHaveCount(60);
    await expect(
      page.getByTestId('costs-table').getByText('費用 01', { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByTestId('costs-table').getByText('費用 60', { exact: true }),
    ).toBeVisible();
    expect(await seriousViolations(page)).toEqual([]);
    await shot(page, 'costs-60', width, height);
  });
}
