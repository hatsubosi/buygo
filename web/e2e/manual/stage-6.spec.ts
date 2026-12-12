// Stage 6 canvas review (docs/wayfinder/impl/stage-6-review.md, items 1-7).
//
// Needs the dev login and the seed data (an open group buy for the home page's
// hero, rate templates, organizer1's group buy and event). It writes two
// announcements under a stamped title and deletes them at the end; nothing else
// is changed. Screenshots go to e2e/screenshots/stage-6-*.png.
import { type APIRequestContext, expect, type Locator, type Page, test } from '@playwright/test';

async function rpc(request: APIRequestContext, origin: string, method: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.UserService/${method}`, {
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

async function rect(target: Locator) {
  return target.evaluate((el) => {
    const { left, right, top, bottom, width, height } = el.getBoundingClientRect();
    return { left, right, top, bottom, width, height };
  });
}

/** The content's edges line up with the top nav's, and the page never scrolls sideways. */
async function expectGutter(page: Page, path: string, width: number) {
  await page.setViewportSize({ width, height: 900 });
  await page.goto(path);
  const tabs = page.locator('nav.tabs');
  const box = path === '/manage' ? page.locator('.page').first() : tabs;
  await expect(box).toBeVisible();
  const { left, right } = await box.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const s = getComputedStyle(el);
    const page = el.classList.contains('page');
    return {
      left: r.left + (page ? parseFloat(s.paddingLeft) : 0),
      right: r.right - (page ? parseFloat(s.paddingRight) : 0),
    };
  });
  const outer = Math.max(0, (width - 1320) / 2);
  const gutter = width >= 768 ? 24 : 10;
  expect(left, `${path} at ${width}: left`).toBeCloseTo(outer + gutter, 0);
  expect(width - right, `${path} at ${width}: right`).toBeCloseTo(outer + gutter, 0);
  const over = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(over, `${path} at ${width}: side scroll`).toBeLessThanOrEqual(0);
}

test('stage 6 review: gutters, admin tables, home hero', async ({ page, browser, baseURL }) => {
  test.setTimeout(180_000);
  const origin = new URL(baseURL!).origin;
  const stamp = `stage-6-${Date.now()}`;
  const ids: string[] = [];
  await signIn(page, 'admin', 'sysadmin');
  try {
    for (const [title, body] of [
      [`${stamp} 一`, '第一行\n第二行\n第三行\n第四行\n第五行'],
      [`${stamp} 二`, '第一行\n第二行\n第三行\n第四行\n第五行'],
    ]) {
      const res = await rpc(page.request, origin, 'CreateAnnouncement', {
        title,
        body,
        pinned: true,
        startsAt: new Date(Date.now() - 60_000).toISOString(),
      });
      ids.push(res.announcement.id);
    }

    // ---- 1: the gutters
    for (const width of [1360, 900, 768, 390]) {
      for (const path of ['users', 'group-buys', 'events', 'templates', 'announcements']) {
        await expectGutter(page, `/admin/${path}`, width);
      }
    }
    const organizer = await (await browser.newContext({ baseURL })).newPage();
    await signIn(organizer, 'organizer1', 'organizer');
    await organizer.goto('/manage');
    const hrefs = async (kind: string) =>
      organizer
        .locator(`a[href^="/manage/${kind}/"]`)
        .evaluateAll((l) => l.map((a) => a.getAttribute('href')!).filter((h) => !/\/new/.test(h)));
    await expect(organizer.locator('a[href^="/manage/g/"]').nth(1)).toBeVisible();
    await expect(organizer.locator('a[href^="/manage/e/"]').nth(1)).toBeVisible();
    const base = (l: string[]) => l[0].split('/').slice(0, 4).join('/');
    const groupBuy = base(await hrefs('g'));
    const event = base(await hrefs('e'));
    const managed = [
      '/manage',
      groupBuy,
      ...['orders', 'payments', 'products', 'costs', 'settings'].map((p) => `${groupBuy}/${p}`),
      event,
      ...['payments', 'settings'].map((p) => `${event}/${p}`),
    ];
    for (const width of [1360, 768, 390]) {
      for (const path of managed) {
        await expectGutter(organizer, path, width);
      }
    }
    await organizer.context().close();

    // ---- 2: the filters are narrow, the search takes the rest
    await page.setViewportSize({ width: 1360, height: 900 });
    await page.goto('/admin/users');
    for (const label of ['依角色篩選', '依狀態篩選']) {
      expect((await rect(page.getByLabel(label))).width).toBeCloseTo(160, 0);
    }
    expect((await rect(page.locator('label.search'))).width).toBeGreaterThan(900);
    await page.screenshot({ path: 'e2e/screenshots/stage-6-users-1360.png', fullPage: true });

    // ---- 3: the rate column
    await page.goto('/admin/templates');
    const cell = page.locator('td[data-label="匯率"]').first();
    await expect(cell).toHaveCSS('text-align', 'right');
    await expect(cell).toHaveCSS('font-weight', '700');
    await expect(page.getByRole('columnheader', { name: '匯率' })).toHaveCSS('text-align', 'right');
    await page.screenshot({ path: 'e2e/screenshots/stage-6-templates-1360.png', fullPage: true });

    // Stacked rows (narrow sections): every label and value starts at the same place.
    for (const width of [768, 390]) {
      await page.setViewportSize({ width, height: 900 });
      for (const label of ['幣別', '匯率', '進位']) {
        const align = await page
          .locator(`td[data-label="${label}"]`)
          .first()
          .evaluate((el) => getComputedStyle(el, '::before').textAlign);
        expect(align, `${width}: ${label}`).toMatch(/^(left|start)$/);
      }
    }

    // ---- 4 and 5: the buttons end at the table's edge; the body's label and hint
    for (const width of [1360, 900]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/admin/announcements');
      const row = page.getByRole('row').filter({ hasText: `${stamp} 一` });
      await expect(row).toBeVisible();
      const gap =
        (await rect(row)).right - (await rect(row.getByRole('button', { name: /^刪除/ }))).right;
      expect(gap, `${width}: 刪除 to the edge`).toBeCloseTo(16, 0);
      const field = page.locator('ui-field', { has: page.locator('[data-field="body"]') });
      await expect(field.locator('.ui-field__name')).toHaveText(/^\s*內文\s*（選填）\s*$/);
      await expect(field.locator('.ui-field__hint')).toHaveText('純文字，可換行');
      await page.screenshot({
        path: `e2e/screenshots/stage-6-announcements-${width}.png`,
        fullPage: true,
      });
    }

    // ---- 6 and 7: the hero is as tall as the side column, from 436 to 640
    for (const width of [1360, 900]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/');
      const hero = page.getByTestId('hero');
      await expect(hero).toBeVisible();
      await expect(page.getByText(`${stamp} 二`)).toBeVisible();
      const heroAndSide = async () => ({
        hero: (await rect(hero)).height,
        side: await page.locator('.side').evaluate((el) => {
          const last = el.lastElementChild!.getBoundingClientRect();
          return last.bottom - el.getBoundingClientRect().top;
        }),
      });
      const normal = await heroAndSide();
      expect(normal.side, 'the side column is taller than the minimum').toBeGreaterThan(436);
      expect(normal.hero).toBeCloseTo(Math.min(640, normal.side), 0);
      await page.screenshot({ path: `e2e/screenshots/stage-6-home-${width}.png`, fullPage: true });

      // Every line of the headline but the last ends with 、 or a space.
      for (const text of ['現在有 1 個團購、1 個活動開放中', '現在有 61 個團購、18 個活動開放中']) {
        const lines = await page.locator('.hello__title').evaluate((el, t) => {
          el.textContent = t;
          const node = el.firstChild!;
          const out: string[] = [];
          let top = Number.NaN;
          for (let i = 0; i < t.length; i++) {
            const range = document.createRange();
            range.setStart(node, i);
            range.setEnd(node, i + 1);
            const r = range.getBoundingClientRect();
            if (r.width > 0 && r.top !== top) {
              out.push('');
              top = r.top;
            }
            out[out.length - 1] += t[i];
          }
          return out;
        }, text);
        for (const line of lines.slice(0, -1)) {
          expect(line, `${width}: ${lines.join(' / ')}`).toMatch(/[、 ]$/);
        }
      }
    }
  } finally {
    for (const id of ids) {
      await rpc(page.request, origin, 'DeleteAnnouncement', { id });
    }
  }
});
