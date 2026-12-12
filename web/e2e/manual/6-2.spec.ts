import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 6-2: the home page shows the site's announcements. A sysadmin
// (dev login) is the only one who can write them, so the script first DELETES
// EVERY EXISTING ANNOUNCEMENT through the RPC (it needs a known starting
// point), and deletes everything it made again at the end, also when it fails.
// Then, at 390 and 1360 width, signed in and as a guest:
//   zero  -> no announcement section, no 全部公告;
//   one   -> exactly one card, no 全部公告;
//   five  -> three expanded, the pinned one (older than the rest) first, 全部公告（5）,
//            which opens a dialog listing all five in the server's order; a body
//            with <b> and line breaks shows literally, no element is made from it.
// A long body must not stretch the desktop hero past 640px, and a long unbroken string
// must not widen the page. seriousViolations runs on the page and on the open
// dialog. Screenshots go to e2e/screenshots/6-2-*.png.
// Needs the stack seeded (a featured group buy), APP_ENV=development, BUYGO_DEV_LOGIN=true.

const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;
const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;

async function rpc(request: APIRequestContext, origin: string, method: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.UserService/${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function deleteAll(request: APIRequestContext, origin: string) {
  const list = await rpc(request, origin, 'ListAnnouncements', {
    page: { limit: 200 },
    includeInactive: true,
  });
  for (const a of (list.announcements ?? []) as { id: string }[]) {
    await rpc(request, origin, 'DeleteAnnouncement', { id: a.id });
  }
}

async function signIn(page: Page, name: string, role: string) {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

async function shot(page: Page, name: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, Math.min(full, 3000)) });
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.screenshot({ path: `e2e/screenshots/6-2-${name}-${width}.png` });
  await page.setViewportSize({ width, height });
}

const mmdd = (iso: string) => {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', {
      timeZone: 'Asia/Taipei',
      month: '2-digit',
      day: '2-digit',
    })
      .formatToParts(new Date(iso))
      .map((x) => [x.type, x.value]),
  );
  return `${p['month']}/${p['day']}`;
};

test('6-2 announcements on the home page', async ({ page, browser, baseURL }) => {
  test.setTimeout(240_000);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const stamp = `${Date.now()}`;
  await signIn(page, `公告管理員-${stamp}`, 'sysadmin');

  const section = (p: Page) => p.getByRole('region', { name: '公告', exact: true });
  const cardTitles = (p: Page) => section(p).getByRole('heading', { level: 2 });
  const openAll = (p: Page, n: number) => p.getByRole('button', { name: `全部公告（${n}）` });

  /** The home page at one width: loaded, and not wider than the screen. */
  async function open(p: Page, width: number, height: number) {
    await p.setViewportSize({ width, height });
    await p.goto('/');
    await expect(p.getByRole('heading', { level: 1 })).toBeVisible();
    const overflow = await p.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  }

  const guestContext = await browser.newContext({ baseURL });
  const guest = await guestContext.newPage();

  try {
    await deleteAll(page.request, origin);

    // ---- zero
    for (const [width, height] of WIDTHS) {
      for (const who of [page, guest]) {
        await open(who, width, height);
        await expect(section(who)).toHaveCount(0);
        await expect(who.getByText('公告 ·')).toHaveCount(0);
        await expect(who.getByRole('button', { name: /全部公告/ })).toHaveCount(0);
      }
      await shot(page, 'zero', width, height);
    }

    // ---- one
    const now = Date.now();
    const iso = (ms: number) => new Date(ms).toISOString();
    await rpc(page.request, origin, 'CreateAnnouncement', {
      title: '12/1 起轉帳帳號更換',
      body: '舊的轉帳帳號 11/30 後停用，\n轉帳前請先到訂單頁確認新的轉帳帳號。',
      pinned: true,
      startsAt: iso(now - 20 * DAY),
    });
    for (const [width, height] of WIDTHS) {
      for (const who of [page, guest]) {
        await open(who, width, height);
        await expect(section(who)).toBeVisible();
        await expect(cardTitles(who)).toHaveText(['12/1 起轉帳帳號更換']);
        await expect(section(who).getByText('置頂', { exact: true })).toHaveCount(1);
        await expect(section(who)).toContainText(`公告 · ${mmdd(iso(now - 20 * DAY))}`);
        await expect(who.getByRole('button', { name: /全部公告/ })).toHaveCount(0);
        // The cards are not links.
        await expect(section(who).getByRole('link')).toHaveCount(0);
      }
      await shot(page, 'one', width, height);
    }

    // ---- five: the pinned one is the oldest, so the server's order is not "newest first".
    await deleteAll(page.request, origin);
    const longBody = '很長的公告內文，一行接著一行。\n'.repeat(40).trim();
    const unbroken = 'WWWWWWWWWW'.repeat(40);
    const five = [
      { title: '置頂：年底前的出貨時間', body: longBody, pinned: true, startsAt: now - 20 * DAY },
      {
        title: '標記要照字面顯示',
        body: '<b>粗體</b>\n第二行 <i>斜體</i>',
        startsAt: now - 1 * HOUR,
      },
      { title: '很長的一串字', body: unbroken, startsAt: now - 1 * DAY },
      { title: '第四則', body: '', startsAt: now - 2 * DAY },
      { title: '第五則', body: '最舊的一則。', startsAt: now - 3 * DAY },
    ];
    for (const a of five) {
      await rpc(page.request, origin, 'CreateAnnouncement', { ...a, startsAt: iso(a.startsAt) });
    }
    const expected = five.map((a) => a.title);

    for (const [width, height] of WIDTHS) {
      for (const who of [page, guest]) {
        await open(who, width, height);
        await expect(cardTitles(who)).toHaveText(expected.slice(0, 3));
        await expect(section(who).getByText('置頂', { exact: true })).toHaveCount(1);
        await expect(
          section(who).locator('article').first().getByText('置頂', { exact: true }),
        ).toBeVisible();
        await expect(openAll(who, 5)).toBeVisible();
        // Never truncated: the last line of the long body is on the page.
        await expect(section(who)).toContainText('一行接著一行。');
        expect(await section(who).locator('article').first().innerText()).toContain(
          longBody.split('\n').at(-1),
        );
        // The markup is text; no element comes out of it.
        await expect(section(who)).toContainText('<b>粗體</b>');
        await expect(section(who).locator('b, i')).toHaveCount(0);
        // The page's order: greeting, then announcements, then 你有 N 件事要處理.
        const pos = await who.evaluate(() => {
          const top = (el: Element | null) => (el ? el.getBoundingClientRect().top : NaN);
          const h1 = document.querySelector('h1');
          const ann = document.querySelector('[aria-label="公告"]');
          const todos = Array.from(document.querySelectorAll('h2')).find((h) =>
            h.textContent?.includes('件事要處理'),
          );
          return { h1: top(h1), ann: top(ann), todos: top(todos ?? null) };
        });
        // 1360 puts the greeting beside the hero, but it is still above the announcements.
        expect(pos.ann).toBeGreaterThan(pos.h1);
        if (!Number.isNaN(pos.todos)) expect(pos.ann).toBeLessThan(pos.todos);
      }

      // The hero follows the side column up to 640 (stage-6-review.md, item 6), no further.
      const hero = page.getByTestId('hero');
      if ((await hero.count()) > 0) {
        const heroBox = await hero.boundingBox();
        const annBox = await section(page).boundingBox();
        if (width < 900) {
          expect(heroBox?.height ?? 0).toBeLessThan(400);
        } else {
          expect(heroBox?.height ?? 0).toBeCloseTo(640, 0);
          expect(annBox?.height ?? 0).toBeGreaterThan(heroBox?.height ?? 0);
        }
      }
      expect(await seriousViolations(page)).toEqual([]);
      await shot(page, 'five', width, height);

      // The dialog: all five, the server's order, nothing else.
      await openAll(page, 5).click();
      const dialog = page.getByRole('dialog', { name: '全部公告' });
      await expect(dialog).toBeVisible();
      await expect(dialog.getByRole('heading', { level: 4 })).toHaveText(expected);
      await expect(dialog.getByRole('link')).toHaveCount(0);
      await expect(dialog).toContainText('<b>粗體</b>');
      await expect(dialog.locator('b, i')).toHaveCount(0);
      await expect(dialog.getByRole('button', { name: '關閉' })).toBeFocused();
      const box = (await dialog.boundingBox()) ?? { x: 0, y: 0, width: 0, height: 0 };
      expect(box.height).toBeLessThanOrEqual(height * 0.85 + 1);
      if (width >= 900) {
        expect(Math.round(box.width)).toBe(640);
      } else {
        // Centred, 16px from each side, not a bottom sheet.
        expect(box.x).toBeGreaterThanOrEqual(15);
        expect(box.x + box.width).toBeLessThanOrEqual(width - 15);
        const mid = box.y + box.height / 2;
        expect(Math.abs(mid - height / 2)).toBeLessThan(height * 0.2);
      }
      // The body scrolls inside the dialog, the title stays.
      const body = dialog.locator('.ui-dialog__body');
      expect(await body.evaluate((el) => getComputedStyle(el).overflowY)).toBe('auto');
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({ path: `e2e/screenshots/6-2-five-dialog-${width}.png` });
      await page.keyboard.press('Escape');
      await expect(dialog).toHaveCount(0);
      await expect(openAll(page, 5)).toBeFocused();
    }

    // ---- the order is the server's: the first one is pinned though it is the oldest.
    const first = await rpc(page.request, origin, 'ListAnnouncements', { page: { limit: 200 } });
    expect((first.announcements as { title: string }[]).map((a) => a.title)).toEqual(expected);
    expect(first.pageInfo.total).toBe(5);
  } finally {
    await deleteAll(page.request, origin);
    await guestContext.close();
  }
});
