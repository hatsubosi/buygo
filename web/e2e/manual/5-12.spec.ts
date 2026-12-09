import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 5-12: the check-in QR and the page a manager opens by scanning
// it. An organizer (甲, dev login) opens 12/20 桌遊聚會; 小明 registers
// 入場 ×2 and 午餐便當. 小明 opens 報到 QR on /e/:id (and finds the same QR
// on /orders) and the test reads the link off the QR's wrapper. 甲 opens
// that link, presses 全部到齊, sees 最後登記, and back on the registration
// list 小明 has arrived. An unrelated member opening the same link is told
// it was not found. Screenshots at 390 width go to e2e/screenshots/.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const DAY = 24 * 60 * 60 * 1000;
const WIDTH = 390;
const HEIGHT = 844;

async function rpc(request: APIRequestContext, origin: string, method: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.EventService/${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signIn(page: Page, name: string, role: string) {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function shot(page: Page, name: string) {
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/5-12-${name}-${WIDTH}.png` });
}

test('5-12 check-in QR and the page behind it', async ({ page, browser, baseURL }) => {
  test.setTimeout(180_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const stamp = `${Date.now()}`;
  const organizer = `甲-${stamp}`;
  const ming = `小明-${stamp}`;
  await page.setViewportSize({ width: WIDTH, height: HEIGHT });

  await signIn(page, organizer, 'organizer');
  const start = Date.now() + 30 * DAY;
  const created = await rpc(page.request, origin, 'CreateEvent', {
    settings: {
      title: '12/20 桌遊聚會',
      startTime: new Date(start).toISOString(),
      endTime: new Date(start + 5 * 60 * 60 * 1000).toISOString(),
      location: '台北市中山區 骰子工坊',
      registrationDeadline: new Date(Date.now() + 28 * DAY).toISOString(),
      allowModification: true,
      payment: { cashEnabled: true },
    },
    items: [
      { name: '入場', price: 300, maxParticipants: 24, allowMultiple: true },
      { name: '午餐便當', price: 150 },
    ],
    discounts: [{ minDistinctItems: 2, discountAmount: 50 }],
  });
  const id = created.event.id as string;
  await rpc(page.request, origin, 'UpdateEventStatus', { id, status: 'LIFECYCLE_STATUS_OPEN' });
  const items = (await rpc(page.request, origin, 'GetEvent', { id })).items as {
    id: string;
    name: string;
  }[];
  const item = (name: string) => items.find((i) => i.name === name)?.id as string;

  // 小明 registers and opens his QR.
  const member = await browser.newContext({ baseURL, viewport: { width: WIDTH, height: HEIGHT } });
  const mine = await member.newPage();
  await signIn(mine, ming, 'user');
  await rpc(mine.request, origin, 'SaveMyRegistration', {
    eventId: id,
    items: [
      { eventItemId: item('入場'), quantity: 2 },
      { eventItemId: item('午餐便當'), quantity: 1 },
    ],
    contact: { platform: 'CONTACT_PLATFORM_LINE', handle: 'ming_line', note: '便當要素食' },
  });
  await mine.goto(`/e/${id}`);
  await mine.getByTestId('registered').getByRole('button', { name: '報到 QR' }).click();
  const dialog = mine.getByRole('dialog', { name: '報到 QR' });
  const qr = dialog.getByTestId('checkin-qr');
  await expect(qr).toBeVisible();
  const url = (await qr.getAttribute('data-checkin-url')) ?? '';
  expect(url).toMatch(new RegExp(`^${origin}/checkin/[A-Za-z0-9_-]{22,}$`));
  await expect(dialog).toContainText(ming);
  await expect(dialog).toContainText('12/20 桌遊聚會');
  await expect(dialog).toContainText('現場請出示給主辦人掃描');
  // The code's text is not shown, only the QR.
  await expect(dialog).not.toContainText(url.split('/').pop() ?? '');
  const canvas = qr.locator('canvas');
  const box = await canvas.boundingBox();
  expect(box?.width ?? 0).toBeGreaterThanOrEqual(240);
  // White behind the code, in dark mode too.
  expect(await qr.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(
    'rgb(255, 255, 255)',
  );
  expect(await seriousViolations(mine)).toEqual([]);
  await shot(mine, 'qr');
  await dialog.getByRole('button', { name: '關閉' }).click();

  // The same QR on /orders.
  await mine.goto('/orders');
  await mine
    .getByTestId('event-cards')
    .getByRole('button', { name: /^報到 QR/ })
    .click();
  await expect(mine.getByTestId('checkin-qr')).toHaveAttribute('data-checkin-url', url);
  expect(await seriousViolations(mine)).toEqual([]);

  // 甲 scans it: 全部到齊, and the page stays with 最後登記.
  await page.goto(url.slice(origin.length));
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(ming);
  await expect(page.getByText('LINE · ming_line')).toBeVisible();
  await expect(page.getByText('便當要素食')).toBeVisible();
  await expect(page.getByTestId('checkin-pay')).toContainText('應補');
  await expect(page.getByRole('button', { name: '記一筆現場收款' })).toBeVisible();
  await expect(page.getByTestId('last-recorded')).toHaveCount(0);
  expect(await seriousViolations(page)).toEqual([]);
  await page.getByRole('button', { name: `${ming} 全部到齊` }).click();
  await expect(page.getByTestId('last-recorded')).toContainText(`· ${organizer}`);
  await expect(page.getByTestId('last-recorded')).toHaveText(
    new RegExp(`^最後登記 \\d{2}:\\d{2} · ${organizer}$`),
  );
  await expect(page.locator('ui-tag', { hasText: '已到齊' })).toBeVisible();
  await expect(page).toHaveURL(url);
  expect(await seriousViolations(page)).toEqual([]);
  await shot(page, 'checkin');

  // Back on the registration list 小明 has arrived.
  await page.getByRole('link', { name: '回報名名單' }).click();
  await expect(page).toHaveURL(new RegExp(`/manage/e/${id}/registrations$`));
  const row = page.locator('[data-registration]', { hasText: ming });
  await expect(row.getByRole('button', { name: `${ming} 入場 ×2，已到齊` })).toBeVisible();
  await expect(row.getByRole('button', { name: `${ming} 午餐便當 ×1，已到` })).toBeVisible();

  // Someone unrelated gets the same answer as an unknown code.
  const other = await browser.newContext({ baseURL, viewport: { width: WIDTH, height: HEIGHT } });
  const stranger = await other.newPage();
  await signIn(stranger, `路人-${stamp}`, 'user');
  await stranger.goto(url.slice(origin.length));
  await expect(
    stranger.getByText('找不到這筆報名，或你不是這個活動的主辦人或管理員'),
  ).toBeVisible();
  await expect(stranger.getByText(ming)).toHaveCount(0);
  expect(await seriousViolations(stranger)).toEqual([]);
  await shot(stranger, 'not-found');

  await member.close();
  await other.close();
});
