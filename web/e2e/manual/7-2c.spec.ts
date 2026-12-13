import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 7-2c (EV-06): time zones. An organizer whose device is in Tokyo or
// New York sets a group buy's deadline and an event's zone, start and end
// through the settings pages, saves, reloads and sees the same inputs; the API
// holds the right instants. A Taipei visitor (the config's timezoneId and the
// default zone) sees the event in its own zone with 「（GMT+9）」 after it and
// the deadlines converted to Taipei time.
// Screenshots at 390 and 1360 go to e2e/screenshots/7-2c/.
// Needs the dev login; makes its own group buys, events and people.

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

/** The whole page, its bottom bar at the bottom; a dialog keeps the window's height. */
async function shot(page: Page, name: string, width: number, height: number) {
  await page.waitForLoadState('networkidle');
  await page.mouse.move(0, 0); // a toast under the pointer stays
  await expect(page.locator('.ui-toast')).toHaveCount(0, { timeout: 10_000 });
  await expect(page.locator('ui-skeleton')).toHaveCount(0);
  expect(await seriousViolations(page)).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.waitForTimeout(300);
  await page.screenshot({ path: `e2e/screenshots/7-2c/${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

const payment = { cashEnabled: true, transferEnabled: true, transferInstructions: '玉山（808）' };
const DAY = 24 * 60 * 60 * 1000;

interface Case {
  /** The organizer's device zone, and the zone the event takes place in. */
  zone: string;
  /** What the organizer types (wall-clock times; the group buy's and the event's deadline in the device zone). */
  deadline: string;
  eventStart: string;
  eventEnd: string;
  /** The instants they name. */
  deadlineAt: string;
  startAt: string;
  endAt: string;
  /** What the settings page says beside the deadline. */
  note: string;
  /** What a Taipei visitor reads. */
  group: string;
  event: RegExp;
  registration: RegExp;
}

const CASES: Case[] = [
  {
    zone: 'Asia/Tokyo',
    deadline: '2027-03-14T23:59',
    eventStart: '2027-03-14T14:00',
    eventEnd: '2027-03-14T18:00',
    deadlineAt: '2027-03-14T14:59:00.000Z',
    startAt: '2027-03-14T05:00:00.000Z',
    endAt: '2027-03-14T09:00:00.000Z',
    note: '日本時間（Asia/Tokyo）',
    // 23:59 in Tokyo is 22:59 in Taipei.
    group: '2027/03/14（日）22:59',
    event: /2027\/03\/14（日）14:00–18:00（GMT\+9）/,
    registration: /報名截止 2027\/03\/14（日）22:59/,
  },
  {
    // The clocks of New York go forward on 2027-03-14 (before 14:00 there) and back on 2027-11-07.
    zone: 'America/New_York',
    // 01:30 on 11-07 happens twice there: the earlier one, 05:30Z, is meant.
    deadline: '2027-11-07T01:30',
    eventStart: '2027-03-14T14:00',
    eventEnd: '2027-03-14T18:00',
    deadlineAt: '2027-11-07T05:30:00.000Z',
    startAt: '2027-03-14T18:00:00.000Z',
    endAt: '2027-03-14T22:00:00.000Z',
    note: '東部時間（America/New_York）',
    group: '2027/11/07（日）13:30',
    event: /2027\/03\/14（日）14:00–18:00（GMT-4）/,
    registration: /報名截止 2027\/11\/07（日）13:30/,
  },
];

async function save(page: Page) {
  await page.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(page.getByText('已儲存', { exact: true })).toBeVisible();
}

for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  for (const c of CASES) {
    test(`7-2c ${c.zone} organizer at ${width}px`, async ({ page, browser, baseURL }) => {
      test.setTimeout(240_000);
      const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
      const stamp = `${width}-${Date.now()}`;
      // The organizer's device is in c.zone; `page` (Taipei) is the visitor.
      const context = await browser.newContext({ baseURL, timezoneId: c.zone });
      const org = await context.newPage();
      await org.setViewportSize({ width, height });
      await signIn(org, `甲-${stamp}`, 'organizer');
      await page.setViewportSize({ width, height });

      const g = 'GroupBuyService/';
      const e = 'EventService/';
      const gbId = (
        await rpc(org.request, origin, `${g}CreateGroupBuy`, {
          settings: {
            title: `冬季零食 ${stamp}`,
            sourceCurrency: 'JPY',
            exchangeRate: '0.2',
            rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
            paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
            payment,
            pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
          },
        })
      ).groupBuy.id as string;
      await rpc(org.request, origin, `${g}AddProduct`, {
        groupBuyId: gbId,
        product: { name: '白色戀人', priceOriginal: '1600', specs: [{ name: '' }] },
      });
      const start = Date.now() + 30 * DAY;
      const evId = (
        await rpc(org.request, origin, `${e}CreateEvent`, {
          settings: {
            title: `桌遊聚會 ${stamp}`,
            startTime: new Date(start).toISOString(),
            endTime: new Date(start + DAY / 4).toISOString(),
            location: '現場',
            allowModification: true,
            payment,
          },
          items: [{ name: '入場', price: 400, allowMultiple: true }],
        })
      ).event.id as string;

      // The group buy's deadline, in the device's zone.
      await org.goto(`/manage/g/${gbId}/settings`);
      const gbDeadline = org.getByLabel('截止時間（選填；時間到自動截止）');
      await expect(gbDeadline).toBeVisible();
      await expect(org.getByText(`${c.note}。已截止後仍可改回開放中。`)).toBeVisible();
      await gbDeadline.fill(c.deadline);
      await save(org);
      await shot(org, `${c.zone.replace('/', '-')}-group-buy-settings`, width, height);
      await org.reload();
      await expect(gbDeadline).toHaveValue(c.deadline);
      const gb = await rpc(org.request, origin, `${g}GetGroupBuy`, { id: gbId });
      expect(new Date(gb.groupBuy.settings.deadline).toISOString()).toBe(c.deadlineAt);

      // The event: its zone, start and end (in that zone), and a deadline (the device's).
      await org.goto(`/manage/e/${evId}/settings`);
      const zone = org.getByRole('combobox', { name: '時區', exact: true });
      await expect(zone).toHaveValue('Asia/Taipei');
      await zone.selectOption(c.zone);
      await org.getByLabel('開始時間', { exact: true }).fill(c.eventStart);
      await org.getByLabel('結束時間', { exact: true }).fill(c.eventEnd);
      await org.getByLabel('報名截止時間（選填；時間到自動截止）').fill(c.deadline);
      await expect(org.locator('.ui-field__hint', { hasText: c.note }).first()).toBeVisible();
      await save(org);
      await shot(org, `${c.zone.replace('/', '-')}-event-settings`, width, height);
      await org.reload();
      await expect(zone).toHaveValue(c.zone);
      await expect(org.getByLabel('開始時間', { exact: true })).toHaveValue(c.eventStart);
      await expect(org.getByLabel('結束時間', { exact: true })).toHaveValue(c.eventEnd);
      await expect(org.getByLabel('報名截止時間（選填；時間到自動截止）')).toHaveValue(c.deadline);
      const ev = await rpc(org.request, origin, `${e}GetEvent`, { id: evId });
      expect(ev.event.settings.timeZone).toBe(c.zone);
      expect(new Date(ev.event.settings.startTime).toISOString()).toBe(c.startAt);
      expect(new Date(ev.event.settings.endTime).toISOString()).toBe(c.endAt);
      expect(new Date(ev.event.settings.registrationDeadline).toISOString()).toBe(c.deadlineAt);

      // Saving again without a change keeps the instants (an untouched field is not read again).
      await save(org);
      const again = await rpc(org.request, origin, `${e}GetEvent`, { id: evId });
      expect(again.event.settings.startTime).toBe(ev.event.settings.startTime);
      expect(again.event.settings.registrationDeadline).toBe(
        ev.event.settings.registrationDeadline,
      );

      // A visitor in Taipei: the event in its own zone with the offset, deadlines in Taipei time.
      await rpc(org.request, origin, `${g}UpdateGroupBuyStatus`, {
        id: gbId,
        status: 'LIFECYCLE_STATUS_OPEN',
      });
      await rpc(org.request, origin, `${e}UpdateEventStatus`, {
        id: evId,
        status: 'LIFECYCLE_STATUS_OPEN',
      });
      await page.goto(`/e/${evId}`);
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
      await expect(page.locator('.intro__text')).toContainText(c.event);
      await expect(page.locator('.intro__text')).toContainText(c.registration);
      await shot(page, `${c.zone.replace('/', '-')}-event-taipei`, width, height);
      await page.goto(`/g/${gbId}`);
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
      await expect(page.locator('body')).toContainText(c.group);
      await shot(page, `${c.zone.replace('/', '-')}-group-buy-taipei`, width, height);
      await context.close();
    });
  }
}
