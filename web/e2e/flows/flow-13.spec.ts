import { randomUUID } from 'node:crypto';
import { expect, test, type APIRequestContext, type Browser } from '@playwright/test';
import { devLogin, resetSeed } from './seed-reset';

// End-to-end flow 13: link previews (連結預覽). organizer1 uploads a cover,
// opens a group buy and an event that everyone can see, and the pages a chat
// service would read carry their Open Graph tags; once the group buy is for
// signed-in people only, its page is the general one. The tags are filled in
// by the web server, so everything here runs against the stack
// (E2E_STACK_URL), not against ng serve.

const STACK = process.env['E2E_STACK_URL'] ?? 'http://localhost:8000';
const GROUP_BUY = '連結預覽團購';
const EVENT = '連結預覽活動';
// 08:00 UTC: the same day in any zone from UTC-8 to UTC+14.
const DEADLINE = '2035-06-15T08:00:00Z';

async function call<T>(request: APIRequestContext, rpc: string, data: object): Promise<T> {
  const res = await request.post(`/api/buygo.v1.${rpc}`, {
    headers: { Origin: new URL(STACK).origin, 'Content-Type': 'application/json' },
    data,
  });
  expect(res.ok(), await res.text()).toBe(true);
  return (await res.json()) as T;
}

/** The content of a preview tag in the page's HTML. */
const tag = (html: string, property: string) =>
  new RegExp(`<meta property="${property}" content="([^"]*)"`).exec(html)?.[1];

async function page200(request: APIRequestContext, path: string): Promise<Buffer> {
  const res = await request.get(path);
  expect(res.status(), path).toBe(200);
  return res.body();
}

/** Width and height from a PNG's header. */
function pngSize(png: Buffer) {
  expect(png.subarray(1, 4).toString('latin1')).toBe('PNG');
  return { width: png.readUInt32BE(16), height: png.readUInt32BE(20) };
}

/** Width and height from a JPEG's frame header. */
function jpegSize(jpeg: Buffer) {
  expect(jpeg.readUInt16BE(0)).toBe(0xffd8);
  for (let at = 2; at + 9 < jpeg.length; at += 2 + jpeg.readUInt16BE(at + 2)) {
    const marker = jpeg[at + 1];
    // SOF0 to SOF15, without the table markers that share the range.
    if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker)) {
      return { width: jpeg.readUInt16BE(at + 7), height: jpeg.readUInt16BE(at + 5) };
    }
  }
  throw new Error('no frame header in the JPEG');
}

/** A 1600×900 PNG, drawn by the browser. */
async function coverPicture(browser: Browser): Promise<Buffer> {
  const context = await browser.newContext({ viewport: { width: 1600, height: 900 } });
  const page = await context.newPage();
  await page.setContent('<body style="margin:0;background:#2b6cb0;font-size:200px">BuyGo</body>');
  const png = await page.screenshot();
  await context.close();
  return png;
}

test('flow 13: link previews', async ({ browser, playwright }) => {
  test.setTimeout(180_000);
  // A visitor with no cookies, as a chat service is.
  const guest = await playwright.request.newContext({ baseURL: STACK });
  const home = await (await guest.get('/')).text();
  test.skip(home.includes('/@vite/client'), 'E2E_STACK_URL is ng serve: it fills in no tags');
  resetSeed();
  const origin = new URL(STACK).origin;
  const card = `${origin}/social-card.png`;

  const context = await browser.newContext({ baseURL: STACK });
  const host = await context.newPage();
  await devLogin(host, 'organizer1', 'organizer');
  const { me } = await call<{ me: { displayName: string } }>(
    host.request,
    'UserService/GetMe',
    {},
  );

  // 1. The organizer uploads a cover, then creates and opens a group buy and an event.
  const { imageKey } = await call<{ imageKey: string }>(
    host.request,
    'UploadService/UploadImage',
    {
      purpose: 'IMAGE_PURPOSE_COVER',
      image: (await coverPicture(browser)).toString('base64'),
    },
  );
  const { groupBuy } = await call<{ groupBuy: { id: string; settings: object } }>(
    host.request,
    'GroupBuyService/CreateGroupBuy',
    {
      settings: {
        title: GROUP_BUY,
        coverImageKey: imageKey,
        deadline: DEADLINE,
        sourceCurrency: 'JPY',
        exchangeRate: '0.22',
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF' }],
        // Open to proposals, so it opens without a product.
        proxy: { proposalsOpen: true },
      },
    },
  );
  await call(host.request, 'GroupBuyService/UpdateGroupBuyStatus', {
    id: groupBuy.id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });
  const { event } = await call<{ event: { id: string } }>(
    host.request,
    'EventService/CreateEvent',
    {
      settings: {
        title: EVENT,
        startTime: '2035-07-01T02:00:00Z',
        endTime: '2035-07-01T08:00:00Z',
        location: '台北',
        timeZone: 'Asia/Taipei',
      },
      items: [{ name: '入場', price: '0' }],
    },
  );
  await call(host.request, 'EventService/UpdateEventStatus', {
    id: event.id,
    status: 'LIFECYCLE_STATUS_OPEN',
  });

  // 2. What a chat service reads.
  const description = `${me.displayName} · 2035/06/15 截止`;
  let picture = '';
  // A product's link has its own address when the segment is a uuid; the
  // product is not looked up.
  const product = `/g/${groupBuy.id}/p/${randomUUID()}`;
  for (const [path, address] of [
    [`/g/${groupBuy.id}`, `/g/${groupBuy.id}`],
    [`/g/${groupBuy.id}/p/x`, `/g/${groupBuy.id}`],
    [product, product],
  ]) {
    const html = (await page200(guest, path)).toString();
    expect(tag(html, 'og:title'), path).toBe(GROUP_BUY);
    expect(tag(html, 'og:url'), path).toBe(`${origin}${address}`);
    expect(tag(html, 'og:description'), path).toBe(description);
    picture = tag(html, 'og:image') ?? '';
    expect(picture, path).toMatch(/\.jpg$/);
    const image = await guest.get(picture);
    expect(image.status(), picture).toBe(200);
    expect(image.headers()['content-type']).toBe('image/jpeg');
    const size = jpegSize(await image.body());
    expect(Number(tag(html, 'og:image:width'))).toBe(size.width);
    expect(Number(tag(html, 'og:image:height'))).toBe(size.height);
    expect(size).toEqual({ width: 1200, height: 675 });
  }
  const eventHtml = (await page200(guest, `/e/${event.id}`)).toString();
  expect(tag(eventHtml, 'og:title')).toBe(EVENT);
  expect(tag(eventHtml, 'og:description')).toBe('2035/07/01 · 台北');
  expect(tag(eventHtml, 'og:image')).toBe(card);
  expect(tag(eventHtml, 'og:url')).toBe(`${origin}/e/${event.id}`);

  // 3. The shared page in a browser: the app renders, with its own tab title.
  const visitorContext = await browser.newContext({ baseURL: STACK });
  const visitor = await visitorContext.newPage();
  await visitor.goto(`/g/${groupBuy.id}`);
  await expect(visitor.getByRole('heading', { level: 1, name: GROUP_BUY })).toBeVisible();
  await expect(visitor).toHaveTitle(`${GROUP_BUY}・BuyGo`);
  await visitorContext.close();

  // 4. For signed-in people only: the page of any hidden thing, and the home page's.
  await call(host.request, 'GroupBuyService/UpdateGroupBuy', {
    id: groupBuy.id,
    settings: { ...groupBuy.settings, visibility: 'ITEM_VISIBILITY_SIGNED_IN' },
  });
  const hidden = await page200(guest, `/g/${groupBuy.id}`);
  expect(tag(hidden.toString(), 'og:image')).toBe(card);
  expect(tag(hidden.toString(), 'og:url')).toBeUndefined();
  expect(hidden.equals(await page200(guest, `/g/${randomUUID()}`))).toBe(true);
  expect(hidden.equals(await page200(guest, '/'))).toBe(true);

  // 5. The general picture.
  const general = await guest.get(card);
  expect(general.status()).toBe(200);
  expect(general.headers()['content-type']).toBe('image/png');
  expect(pngSize(await general.body())).toEqual({ width: 1200, height: 630 });

  await context.close();
  await guest.dispose();
});
