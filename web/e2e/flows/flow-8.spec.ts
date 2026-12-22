import { expect, test, type Page } from '@playwright/test';
import QRCode from 'qrcode';
import { seriousViolations } from '../a11y';
import { devLogin, myCheckinCode, openEventId, resetSeed } from './seed-reset';

// End-to-end flow 8: organizer1 checks people in at the door, on a phone.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET). In the
// seed user1 holds 入場 ×2 with one seat arrived, and user2 (入場, 紀念骰子)
// has not arrived.
//
// The camera is a canvas: getUserMedia is replaced by a stream that shows
// whatever picture the test puts up, so the panel's own camera and decoding
// code runs as it does on a phone.

interface CameraWindow {
  __showQr(url: string): Promise<void>;
  __denyCamera: boolean;
  __tracks: MediaStreamTrack[];
}

function fakeCamera(): void {
  const camera = window as unknown as CameraWindow;
  const canvas = document.createElement('canvas');
  canvas.width = 1280;
  canvas.height = 720;
  const ctx = canvas.getContext('2d');
  let picture: HTMLImageElement | null = null;
  let tick = 0;
  setInterval(() => {
    if (!ctx) return;
    ctx.fillStyle = '#5a6470';
    ctx.fillRect(0, 0, 1280, 720);
    // Something moves, so frames keep coming.
    ctx.fillStyle = '#7c8794';
    ctx.fillRect((tick++ * 7) % 1280, 0, 40, 720);
    if (picture) ctx.drawImage(picture, 440, 160, 400, 400);
  }, 80);
  camera.__showQr = (url) =>
    new Promise((resolve) => {
      const image = new Image();
      image.onload = () => {
        picture = image;
        resolve();
      };
      image.src = url;
    });
  camera.__denyCamera = false;
  camera.__tracks = [];
  navigator.mediaDevices.getUserMedia = async () => {
    if (camera.__denyCamera) throw new DOMException('denied', 'NotAllowedError');
    const stream = canvas.captureStream(12);
    camera.__tracks.push(...stream.getTracks());
    return stream;
  };
}

/** Holds a QR of `text` up to the camera. */
async function show(page: Page, text: string): Promise<void> {
  const url = await QRCode.toDataURL(text, { errorCorrectionLevel: 'M', margin: 4, width: 400 });
  await page.evaluate((u) => (window as unknown as CameraWindow).__showQr(u), url);
}

test('flow 8: checking people in at the door', async ({ browser, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;

  // user2's code: only its owner is given it.
  const memberContext = await browser.newContext({ baseURL });
  const member = await memberContext.newPage();
  await devLogin(member, 'user2', 'user');
  const event = await openEventId(member.request, origin);
  const code = await myCheckinCode(member.request, origin, event);
  await memberContext.close();

  const context = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 } });
  await context.addInitScript(fakeCamera);
  const page = await context.newPage();
  let recorded = 0;
  page.on('request', (request) => {
    if (request.url().endsWith('/SetAttendance')) recorded++;
  });
  await devLogin(page, 'organizer1', 'organizer');
  await page.goto(`/manage/e/${event}/registrations`);
  const roster = page.getByTestId('registrations-table');
  const user1 = roster.getByTestId('registration').filter({ hasText: 'user1' });
  const user2 = roster.getByTestId('registration').filter({ hasText: 'user2' });
  await expect(user1).toBeVisible();

  // A row of several seats: a press adds one, and a full row stays full.
  const entry = user1.getByTestId('attendance-card').filter({ hasText: '入場 ×2' });
  const count = entry.locator('.box');
  await expect(count).toHaveAttribute('data-count', '1');
  await entry.getByRole('button', { name: /^user1 入場 ×2.*點一下加一$/ }).click();
  await expect(count).toHaveAttribute('data-count', '2');
  await expect.poll(() => recorded).toBe(1);
  await entry.getByRole('button', { name: /^user1 入場 ×2/ }).click();
  await page.waitForTimeout(400);
  await expect(count).toHaveAttribute('data-count', '2');
  expect(recorded).toBe(1);

  // 掃報到碼: the camera opens over the roster.
  await page.getByTestId('scan-open').locator('visible=true').click();
  const finder = page.getByTestId('scan-finder');
  await expect(finder).toHaveAttribute('data-camera', 'on', { timeout: 15_000 });
  await expect(page.getByTestId('scan-tip')).toHaveText('把報到碼對準框內');
  expect(await seriousViolations(page)).toEqual([]);

  // user2's code: their registration comes up, and 全部到齊 records it.
  await show(page, `${origin}/checkin/${code}`);
  const scanned = page.getByTestId('scanned');
  await expect(scanned).toContainText('user2', { timeout: 15_000 });
  await expect(page.getByTestId('scan-tip')).toHaveText('掃到了：user2');
  await scanned.getByRole('button', { name: 'user2 全部到齊' }).click();
  await expect(scanned.getByTestId('all-in')).toHaveText('已到齊');
  expect(await seriousViolations(page)).toEqual([]);
  const afterAll = recorded;
  expect(afterAll).toBeGreaterThan(1);

  // Something that is no check-in code says so; the camera stays on.
  await show(page, 'https://example.com/hello');
  const result = page.getByTestId('scan-result');
  await expect(result).toHaveAttribute('data-result', 'not-code', { timeout: 15_000 });
  await expect(result).toContainText('這不是報到碼');
  await expect(finder).toHaveAttribute('data-camera', 'on');

  // The same person again: how things stand, and nothing is recorded twice.
  await show(page, `${origin}/checkin/${code}`);
  await expect(scanned.getByTestId('all-in')).toHaveText('已到齊', { timeout: 15_000 });
  await page.waitForTimeout(500);
  expect(recorded).toBe(afterAll);

  // 回名單: the camera stops, and the roster shows what was recorded in the panel.
  await page.getByTestId('scan-close').click();
  await expect(finder).toHaveCount(0);
  const live = () =>
    page.evaluate(
      () =>
        (window as unknown as CameraWindow).__tracks.filter((t) => t.readyState === 'live').length,
    );
  expect(await live()).toBe(0);
  await expect(user2.getByTestId('all-in')).toHaveText('已到齊');

  // No camera: the panel says so and sends the organizer back to the search.
  await page.evaluate(() => ((window as unknown as CameraWindow).__denyCamera = true));
  await page.getByTestId('scan-open').locator('visible=true').click();
  await expect(finder).toHaveAttribute('data-camera', 'off', { timeout: 15_000 });
  await expect(page.getByTestId('scan-tip')).toContainText('開不了相機');
  expect(await seriousViolations(page)).toEqual([]);
  await page.getByRole('button', { name: '回名單搜尋' }).click();
  await expect(finder).toHaveCount(0);
  await expect(page.getByTestId('registrations-search')).toBeFocused();
  await context.close();
});

// An iPhone's Safari has no BarcodeDetector: there the panel fetches its own
// decoders, two chunks that only the built site can show to be whole.
test('flow 8: scanning where the browser reads no QR itself', async ({ browser, baseURL }) => {
  test.setTimeout(120_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;

  const memberContext = await browser.newContext({ baseURL });
  const member = await memberContext.newPage();
  await devLogin(member, 'user2', 'user');
  const event = await openEventId(member.request, origin);
  const code = await myCheckinCode(member.request, origin, event);
  await memberContext.close();

  const context = await browser.newContext({ baseURL, viewport: { width: 390, height: 844 } });
  await context.addInitScript(fakeCamera);
  await context.addInitScript(() => {
    delete (window as unknown as { BarcodeDetector?: unknown }).BarcodeDetector;
  });
  const page = await context.newPage();
  await devLogin(page, 'organizer1', 'organizer');
  await page.goto(`/manage/e/${event}/registrations`);
  expect(await page.evaluate(() => 'BarcodeDetector' in window)).toBe(false);
  await page.getByTestId('scan-open').locator('visible=true').click();
  await expect(page.getByTestId('scan-finder')).toHaveAttribute('data-camera', 'on', {
    timeout: 15_000,
  });
  await show(page, `${origin}/checkin/${code}`);
  await expect(page.getByTestId('scanned')).toContainText('user2', { timeout: 15_000 });
  await expect(page.getByTestId('scan-tip')).toHaveText('掃到了：user2');
  await context.close();
});

test('flow 8: registering someone at the door who has no account', async ({ page, baseURL }) => {
  test.setTimeout(120_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  await page.setViewportSize({ width: 1360, height: 900 });
  await devLogin(page, 'organizer1', 'organizer');
  const event = await openEventId(page.request, origin);
  await page.goto(`/manage/e/${event}/registrations`);
  const roster = page.getByTestId('registrations-table');
  const rows = roster.getByTestId('registration');
  await expect(rows).toHaveCount(3);
  const answered = (rpc: string) =>
    page.waitForResponse((r) => r.url().endsWith(`/${rpc}`) && r.ok());

  // A name and one item: no user ID and no contact are asked for.
  await page.getByRole('button', { name: '現場報名', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('名字').fill('現場小安');
  await dialog.getByRole('button', { name: '增加 入場' }).click();
  expect(await seriousViolations(page)).toEqual([]);
  const added = answered('AddWalkInRegistration');
  await dialog.getByRole('button', { name: '建立報名' }).click();
  await added;
  const walkIn = rows.filter({ hasText: '現場小安' });
  await expect(rows).toHaveCount(4);
  await expect(walkIn.locator('ui-tag.who__tag')).toHaveText('現場');

  // A payment taken at the door.
  await walkIn.getByRole('button', { name: '付款紀錄 現場小安' }).click();
  await dialog.getByRole('button', { name: '記一筆收款' }).click();
  const paid = answered('AddRegistrationPayment');
  await dialog.getByRole('button', { name: '記下收款' }).click();
  await paid;
  await expect(dialog).toContainText('付款紀錄：現場小安');
  await dialog.getByRole('button', { name: '關閉' }).click();
  await expect(walkIn.getByTestId('registration-money')).toContainText('已付清');

  // The name is corrected.
  await walkIn.getByTestId('registration-name').click();
  await dialog.getByLabel('名字').fill('現場小美');
  const saved = answered('UpdateWalkInRegistration');
  await dialog.getByRole('button', { name: '儲存修改' }).click();
  await saved;
  const renamed = rows.filter({ hasText: '現場小美' });
  await expect(renamed).toHaveCount(1);

  // Money was taken: refunded first, then the registration can be removed (RG-10).
  await renamed.getByRole('button', { name: '付款紀錄 現場小美' }).click();
  await dialog.getByRole('button', { name: '記一筆收款' }).click();
  await dialog.getByLabel('退款（退錢給成員）').check();
  await dialog.getByTestId('pay-amount').fill('300');
  const refunded = answered('AddRegistrationPayment');
  await dialog.getByRole('button', { name: '記下退款' }).click();
  await refunded;
  await dialog.getByRole('button', { name: '關閉' }).click();
  await renamed.getByTestId('registration-name').click();
  await dialog.getByRole('button', { name: '移除報名' }).click();
  await expect(dialog).toContainText('移除 現場小美 的報名？');
  const removed = answered('RemoveRegistration');
  await dialog.getByRole('button', { name: '移除報名' }).click();
  await removed;
  await expect(rows).toHaveCount(3);
});
