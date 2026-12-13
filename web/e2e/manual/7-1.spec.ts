import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fromBinary, toBinary } from '@bufbuild/protobuf';
import AxeBuilder from '@axe-core/playwright';
import {
  expect,
  test,
  type APIRequestContext,
  type Browser,
  type BrowserContext,
  type Page,
  type Route,
} from '@playwright/test';
import ts from 'typescript';
import { GetEventResponseSchema } from '../../src/app/core/api/gen/buygo/v1/event_pb';
import { GetGroupBuyResponseSchema } from '../../src/app/core/api/gen/buygo/v1/groupbuy_pb';
import { openEventId, openGroupBuyId, resetSeed } from '../flows/seed-reset';

// Work item 7-1: every route of the app, for docs/ux-review.md.
//
// - Reads the route files and fails if ROUTES below misses a page or has one
//   too many, or if docs/ux-review.md does not have one section per page.
// - Screenshots every page at 390 and 1360 into e2e/screenshots/7-1/, with the
//   number of axe violations (WCAG A and AA, every impact), the sideways
//   overflow and (at 390) the controls under 44px in e2e/screenshots/7-1/report.json and in the output. They are
//   findings for the review, so they do not fail the run.
// - Screenshots every page loading, empty, failing and (pages of one thing)
//   not found into 7-1/states/, by intercepting the RPCs, with the page's text
//   in 7-1/states.json.
// - Screenshots the states that have a canvas but no route into 7-1/extra/.
//
// Starts by resetting and re-seeding the database (E2E_SEED_RESET, see
// flows/seed-reset.ts). Needs the dev login. Run the whole file, not one test.

const OUT = 'e2e/screenshots/7-1';
const WIDTHS = [
  [390, 844],
  [1360, 900],
] as const;
const DAY = 24 * 60 * 60 * 1000;
const FAILURE = '測試用的錯誤原因';

type Who = 'guest' | 'user2' | 'user3' | 'user4' | 'user5' | 'organizer1' | 'organizer2' | 'admin';

interface Entry {
  /** As the route files write it. */
  route: string;
  /** The name of the screenshots. */
  slug: string;
  who: Who;
  url: () => string;
  /** Walks to the page when a direct visit does not show it (the order draft). */
  walk?: (page: Page) => Promise<void>;
}

/** Filled by the set-up. */
const ids = {
  g: '',
  product: '',
  e: '',
  order: '',
  code: '',
  invite: '',
  shop: '',
  late: '',
  closed: '',
  lockedEvent: '',
  reported: '',
};

/** 團購頁 → 注意事項 → 取貨與聯絡 → 確認, stopping at the wanted page. */
async function walkDraft(page: Page, stop: 'notice' | 'checkout' | 'confirm') {
  await page.goto(`/g/${ids.shop}`);
  await page.getByRole('button', { name: '增加 白巧克力' }).click();
  await page.getByRole('button', { name: '增加 黑巧克力' }).click();
  await page.getByRole('button', { name: '下一步：注意事項' }).filter({ visible: true }).click();
  await expect(page).toHaveURL(/\/notice$/);
  if (stop === 'notice') return;
  await page.getByRole('checkbox', { name: '我已閱讀並同意以上注意事項' }).check();
  await page.getByRole('button', { name: '同意並繼續' }).click();
  await expect(page).toHaveURL(/\/checkout$/);
  if (stop === 'checkout') return;
  await page.locator('label.option', { hasText: '自取' }).click();
  await page.getByLabel('聯絡方式').selectOption({ label: 'LINE' });
  await page.getByLabel('ID', { exact: true }).fill('user5');
  await page.getByRole('button', { name: '確認訂單內容' }).click();
  await expect(page).toHaveURL(/\/confirm$/);
}

const ROUTES: Entry[] = [
  { route: '/login', slug: 'login', who: 'guest', url: () => '/login' },
  { route: '/', slug: 'home', who: 'user2', url: () => '/' },
  { route: '/g/:id', slug: 'g', who: 'user5', url: () => `/g/${ids.g}` },
  {
    route: '/g/:id/p/:productId',
    slug: 'g-product',
    who: 'user5',
    url: () => `/g/${ids.g}/p/${ids.product}`,
  },
  {
    route: '/g/:id/notice',
    slug: 'g-notice',
    who: 'user5',
    url: () => `/g/${ids.shop}/notice`,
    walk: (p) => walkDraft(p, 'notice'),
  },
  {
    route: '/g/:id/checkout',
    slug: 'g-checkout',
    who: 'user5',
    url: () => `/g/${ids.shop}/checkout`,
    walk: (p) => walkDraft(p, 'checkout'),
  },
  {
    route: '/g/:id/confirm',
    slug: 'g-confirm',
    who: 'user5',
    url: () => `/g/${ids.shop}/confirm`,
    walk: (p) => walkDraft(p, 'confirm'),
  },
  { route: '/g/:id/order', slug: 'g-order', who: 'user2', url: () => `/g/${ids.g}/order` },
  { route: '/g/:id/order/pay', slug: 'g-pay', who: 'user3', url: () => `/g/${ids.g}/order/pay` },
  { route: '/e/:id', slug: 'e', who: 'user4', url: () => `/e/${ids.e}` },
  { route: '/e/:id/pay', slug: 'e-pay', who: 'user2', url: () => `/e/${ids.e}/pay` },
  { route: '/invite/:token', slug: 'invite', who: 'user5', url: () => `/invite/${ids.invite}` },
  {
    route: '/checkin/:code',
    slug: 'checkin',
    who: 'organizer1',
    url: () => `/checkin/${ids.code}`,
  },
  { route: '/admin/users', slug: 'admin-users', who: 'admin', url: () => '/admin/users' },
  {
    route: '/admin/group-buys',
    slug: 'admin-group-buys',
    who: 'admin',
    url: () => '/admin/group-buys',
  },
  { route: '/admin/events', slug: 'admin-events', who: 'admin', url: () => '/admin/events' },
  {
    route: '/admin/templates',
    slug: 'admin-templates',
    who: 'admin',
    url: () => '/admin/templates',
  },
  {
    route: '/admin/announcements',
    slug: 'admin-announcements',
    who: 'admin',
    url: () => '/admin/announcements',
  },
  { route: '/orders', slug: 'orders', who: 'user2', url: () => '/orders' },
  { route: '/me', slug: 'me', who: 'organizer1', url: () => '/me' },
  { route: '/me/tokens', slug: 'me-tokens', who: 'organizer1', url: () => '/me/tokens' },
  { route: '/manage', slug: 'manage', who: 'organizer1', url: () => '/manage' },
  { route: '/manage/g/new', slug: 'manage-g-new', who: 'organizer1', url: () => '/manage/g/new' },
  ...(
    [
      ['settings', 'settings'],
      ['products', 'products'],
      ['progress', 'progress'],
      ['progress/batch', 'batch'],
      ['orders', 'orders'],
      ['orders/new', 'orders-new'],
      ['payments', 'payments'],
      ['costs', 'costs'],
    ] as const
  ).map(([tab, slug]): Entry => ({
    route: `/manage/g/:id/${tab}`,
    slug: `manage-g-${slug}`,
    who: 'organizer1',
    url: () => `/manage/g/${ids.g}/${tab}`,
  })),
  {
    route: '/manage/g/:id/orders/:orderId',
    slug: 'manage-g-order',
    who: 'organizer1',
    url: () => `/manage/g/${ids.g}/orders/${ids.order}`,
  },
  {
    route: '/manage/g/:id/orders/:orderId/deliver',
    slug: 'manage-g-deliver',
    who: 'organizer1',
    url: () => `/manage/g/${ids.g}/orders/${ids.order}/deliver`,
  },
  { route: '/manage/e/new', slug: 'manage-e-new', who: 'organizer1', url: () => '/manage/e/new' },
  ...(['registrations', 'payments', 'settings'] as const).map((tab): Entry => ({
    route: `/manage/e/:id/${tab}`,
    slug: `manage-e-${tab}`,
    who: 'organizer1',
    url: () => `/manage/e/${ids.e}/${tab}`,
  })),
];

/**
 * The pages in a route file: every route with a component and no children.
 * Redirects and the frames around child routes are not pages.
 */
function pagesIn(file: string, variable: string, prefix: string): string[] {
  const source = ts.createSourceFile(
    file,
    readFileSync(file, 'utf8'),
    ts.ScriptTarget.Latest,
    true,
  );
  const found: string[] = [];
  const walk = (list: ts.ArrayLiteralExpression, base: string) => {
    for (const element of list.elements) {
      if (ts.isSpreadElement(element)) {
        // dev/ui; the production build swaps the file for an empty one.
        expect(element.getText(), `${file}: unknown spread`).toBe('...DEV_ROUTES');
        continue;
      }
      if (!ts.isObjectLiteralExpression(element)) throw new Error(`${file}: ${element.getText()}`);
      const props = new Map(
        element.properties
          .filter(ts.isPropertyAssignment)
          .map((p) => [p.name.getText(), p.initializer] as const),
      );
      const own = props.get('path');
      if (!own || !ts.isStringLiteral(own)) throw new Error(`${file}: a route without a path`);
      const full = own.text ? `${base}/${own.text}` : base;
      const children = props.get('children');
      if (children && ts.isArrayLiteralExpression(children)) walk(children, full);
      else if (props.has('loadChildren')) {
        expect(full, `${file}: unknown child routes`).toBe('/manage');
        found.push(...pagesIn('src/app/features/manage/manage.routes.ts', 'MANAGER_ROUTES', full));
      } else if (props.has('loadComponent') || props.has('component')) found.push(full || '/');
      else if (!props.has('redirectTo')) throw new Error(`${file}: ${full} is no page or redirect`);
    }
  };
  const visit = (node: ts.Node) => {
    if (
      ts.isVariableDeclaration(node) &&
      node.name.getText() === variable &&
      node.initializer &&
      ts.isArrayLiteralExpression(node.initializer)
    ) {
      walk(node.initializer, prefix);
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
}

async function rpc(request: APIRequestContext, origin: string, method: string, body: unknown) {
  const res = await request.post(`/api/buygo.v1.${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: body,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

const ROLE: Partial<Record<Who, string>> = {
  organizer1: 'organizer',
  organizer2: 'organizer',
  admin: 'sysadmin',
};

/** One signed-in context per person, kept for the whole file. */
const contexts = new Map<Who, BrowserContext>();
async function pageOf(browser: Browser, baseURL: string | undefined, who: Who): Promise<Page> {
  let context = contexts.get(who);
  if (!context) {
    context = await browser.newContext({ baseURL });
    contexts.set(who, context);
    if (who !== 'guest') {
      const page = await context.newPage();
      const query = new URLSearchParams({ name: who, role: ROLE[who] ?? 'user', redirect: '/' });
      await page.goto(`/auth/dev/login?${query.toString()}`);
      await expect(page).toHaveURL(/\/$/);
      await page.close();
    }
  }
  return context.newPage();
}

/** Waits for the content: no skeleton, no request in flight, animations over. */
async function settle(page: Page) {
  await page.waitForLoadState('networkidle');
  await expect(page.locator('ui-skeleton')).toHaveCount(0);
  await page.evaluate(() =>
    Promise.all(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  );
}

/** The whole page with its bottom bars at the bottom, as high as the content. */
async function shoot(page: Page, file: string, width: number, height: number) {
  await page.evaluate(() => window.scrollTo(0, 0));
  const full = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height: Math.max(height, full) });
  // Let the taller window be painted, or the fixed bars are missing from the picture.
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await page.waitForTimeout(150);
  await page.screenshot({ path: `${OUT}/${file}` });
  await page.setViewportSize({ width, height });
}

const overflowOf = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

/** Links, buttons and fields smaller than 44px (frontend.md), counting a label as part of its field. */
const smallTargets = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea')]
      .map((el) => {
        const own = el.getBoundingClientRect();
        const label = el.closest('label')?.getBoundingClientRect();
        const size = (r: DOMRect) => Math.min(r.width, r.height);
        const r = label && size(label) > size(own) ? label : own;
        const name = el.getAttribute('aria-label') ?? el.innerText ?? '';
        return { name: name.trim().slice(0, 30), tag: el.tagName, w: r.width, h: r.height };
      })
      .filter((t) => t.w > 1 && t.h > 1 && (t.w < 43.5 || t.h < 43.5))
      .map((t) => `${t.tag.toLowerCase()} "${t.name}" ${Math.round(t.w)}x${Math.round(t.h)}`),
  );

const pathOf = (page: Page) => new URL(page.url()).pathname;

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser, baseURL }) => {
  test.setTimeout(240_000);
  rmSync(OUT, { recursive: true, force: true });
  for (const dir of ['', '/states', '/extra']) mkdirSync(OUT + dir, { recursive: true });
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;

  const organizer = await pageOf(browser, baseURL, 'organizer1');
  const as = organizer.request;
  ids.g = await openGroupBuyId(as, origin);
  ids.e = await openEventId(as, origin);
  const shop = await rpc(as, origin, 'GroupBuyService/GetGroupBuy', { id: ids.g });
  ids.product = (shop.products as { id: string; name: string }[]).find((p) =>
    p.name.includes('白色戀人'),
  )!.id;
  const orders = (
    await rpc(as, origin, 'GroupBuyService/ListGroupBuyOrders', { groupBuyId: ids.g })
  ).orders as { id: string; user: { displayName: string } }[];
  ids.order = orders.find((o) => o.user.displayName === 'user3')!.id;
  ids.reported = orders.find((o) => o.user.displayName === 'user2')!.id;
  ids.invite = (
    await rpc(as, origin, 'GroupBuyService/CreateManagerInvite', { groupBuyId: ids.g })
  ).token;

  // A group buy with a notice for the ordering steps, one whose pickup is
  // chosen on arrival, and one that closes after user4 ordered.
  const make = async (title: string, more: object) => {
    const id = (
      await rpc(as, origin, 'GroupBuyService/CreateGroupBuy', {
        settings: {
          title,
          description: '白色戀人與面膜，十二月底一起寄回台灣。',
          deadline: new Date(Date.now() + 15 * DAY).toISOString(),
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: 'ROUNDING_METHOD_ROUND', digit: 1 },
          paymentTiming: 'PAYMENT_TIMING_AT_ORDER',
          payment: {
            cashEnabled: true,
            transferEnabled: true,
            transferInstructions: '玉山銀行（808）\n戶名：小安\n轉帳帳號：0123-456-789',
          },
          pickupOptions: [
            { type: 'PICKUP_TYPE_SELF', fee: 0, note: '面交（限雙北）' },
            { type: 'PICKUP_TYPE_HOME', fee: 120, note: '黑貓宅急便' },
            { type: 'PICKUP_TYPE_STORE', fee: 60, note: '7-11 或全家' },
          ],
          ...more,
        },
      })
    ).groupBuy.id as string;
    const product = (
      await rpc(as, origin, 'GroupBuyService/AddProduct', {
        groupBuyId: id,
        product: {
          name: '白色戀人 18 枚入',
          priceOriginal: '1490',
          specs: [{ name: '白巧克力' }, { name: '黑巧克力' }],
        },
      })
    ).product as { specs: { id: string }[] };
    await rpc(as, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
      id,
      status: 'LIFECYCLE_STATUS_OPEN',
    });
    return { id, spec: product.specs[0].id };
  };
  ids.shop = (
    await make('冬季東京零食代購', { noticeText: '價格已含代購費與海外運費。\n先付款才會下單。' })
  ).id;
  const late = await make('首爾美妝代購', { pickupTiming: 'PICKUP_TIMING_AT_ARRIVAL' });
  ids.late = late.id;
  const closed = await make('秋季大阪藥妝代購', {});
  ids.closed = closed.id;
  const member = await pageOf(browser, baseURL, 'user4');
  const contact = { platform: 'CONTACT_PLATFORM_LINE', handle: 'user4-line' };
  await rpc(member.request, origin, 'GroupBuyService/SaveMyOrder', {
    groupBuyId: late.id,
    items: [{ specId: late.spec, quantity: 2 }],
    contact,
  });
  await rpc(member.request, origin, 'GroupBuyService/SaveMyOrder', {
    groupBuyId: closed.id,
    items: [{ specId: closed.spec, quantity: 2 }],
    contact,
    pickup: { type: 'PICKUP_TYPE_SELF' },
  });
  await rpc(as, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
    id: closed.id,
    status: 'LIFECYCLE_STATUS_CLOSED',
  });

  // An event that closes after user4 registered.
  const start = Date.now() + 30 * DAY;
  const event = await rpc(as, origin, 'EventService/CreateEvent', {
    settings: {
      title: '秋季桌遊聚會',
      startTime: new Date(start).toISOString(),
      endTime: new Date(start + DAY / 4).toISOString(),
      location: '台北市中山區',
      registrationDeadline: new Date(Date.now() + 28 * DAY).toISOString(),
      payment: { cashEnabled: true },
    },
    items: [{ name: '入場', price: 300, allowMultiple: true }],
    discounts: [],
  });
  ids.lockedEvent = event.event.id;
  const eventStatus = (status: string) =>
    rpc(as, origin, 'EventService/UpdateEventStatus', { id: ids.lockedEvent, status });
  await eventStatus('LIFECYCLE_STATUS_OPEN');
  await rpc(member.request, origin, 'EventService/SaveMyRegistration', {
    eventId: ids.lockedEvent,
    items: [{ eventItemId: event.items[0].id, quantity: 1 }],
    contact,
  });
  await eventStatus('LIFECYCLE_STATUS_CLOSED');

  // user1's check-in code: only the registrant's own answer carries it.
  const scanned = await browser.newContext({ baseURL });
  const user1 = await scanned.newPage();
  await user1.goto('/auth/dev/login?name=user1&role=user&redirect=/');
  ids.code = (
    await rpc(user1.request, origin, 'EventService/GetMyEventRegistration', { eventId: ids.e })
  ).registration.checkinCode;
  await scanned.close();
  await organizer.close();
  await member.close();
  for (const [key, value] of Object.entries(ids)) expect(value, `ids.${key}`).toBeTruthy();
});

test.afterAll(async () => {
  for (const context of contexts.values()) await context.close();
});

test('the list of pages matches the route files and docs/ux-review.md', () => {
  const inFiles = pagesIn('src/app/app.routes.ts', 'routes', '');
  console.log(`pages in the route files: ${inFiles.length}`);
  expect(ROUTES.map((r) => r.route).sort()).toEqual([...inFiles].sort());
  const doc = readFileSync(path.resolve('../docs/ux-review.md'), 'utf8');
  const inDoc = [...doc.matchAll(/^### \d+\. `([^`]+)`/gm)].map((m) => m[1]);
  console.log(`sections in docs/ux-review.md: ${inDoc.length}`);
  expect(inDoc.sort()).toEqual([...inFiles].sort());
});

test('every page at 390 and 1360', async ({ browser, baseURL }) => {
  test.setTimeout(900_000);
  const report: Record<string, unknown>[] = [];
  for (const entry of ROUTES) {
    for (const [width, height] of WIDTHS) {
      const page = await pageOf(browser, baseURL, entry.who);
      const problems: string[] = [];
      page.on('console', (m) => {
        if (m.type() === 'error') problems.push(m.text());
      });
      page.on('pageerror', (e) => problems.push(String(e)));
      await page.setViewportSize({ width, height });
      if (entry.walk) await entry.walk(page);
      else await page.goto(entry.url());
      await settle(page);
      // A page that sent us elsewhere is not the page under review.
      expect(pathOf(page), entry.route).toBe(entry.url());
      await expect(page.getByText('讀取失敗')).toHaveCount(0);
      await shoot(page, `${entry.slug}-${width}.png`, width, height);
      const axe = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
        .analyze();
      const violations = axe.violations.map((v) => ({
        id: v.id,
        impact: v.impact,
        targets: v.nodes.map((n) => n.target.join(' ')),
      }));
      const line = {
        route: entry.route,
        width,
        violations: violations.length,
        overflow: await overflowOf(page),
        h1: await page.locator('h1').filter({ visible: true }).count(),
        title: await page.title(),
        details: violations,
        small: width < 768 ? await smallTargets(page) : [],
        console: problems,
      };
      report.push(line);
      console.log(
        `${entry.route} ${width}: axe ${line.violations}, overflow ${line.overflow}, h1 ${line.h1}, console ${problems.length}, under 44px ${line.small.length}`,
      );
      await page.close();
    }
  }
  writeFileSync(`${OUT}/report.json`, JSON.stringify(report, null, 2));
  expect(report).toHaveLength(ROUTES.length * WIDTHS.length);
});

type State = 'loading' | 'empty' | 'error' | 'notfound';

/** Answers every RPC but GetMe, which decides whether the page opens at all. */
async function fake(page: Page, state: State) {
  const refuse = (route: Route, status: number, code: string) =>
    route.fulfill({
      status,
      contentType: 'application/json',
      body: JSON.stringify({ code, message: FAILURE }),
    });
  await page.route('**/auth/providers', async (route) => {
    if (state === 'loading') return; // never answered
    if (state === 'empty') return route.fulfill({ json: { providers: [], dev_login: false } });
    return route.fulfill({ status: 500, body: '' });
  });
  await page.route('**/api/buygo.v1.*/*', async (route) => {
    const method = route.request().url().split('/').pop()!;
    if (method === 'GetMe') return route.continue();
    if (state === 'loading') return; // never answered
    if (state === 'error') return refuse(route, 500, 'internal');
    if (state === 'notfound') return refuse(route, 404, 'not_found');
    const keep = ['GetOrder', 'GetManagerInvite', 'GetRegistrationByCheckinCode'];
    if (keep.includes(method)) return route.continue();
    // An empty body is the empty message: no rows, no order, zeros. The two
    // pages of one thing keep it and lose what it contains.
    if (method === 'GetGroupBuy') {
      const response = await route.fetch();
      const message = fromBinary(GetGroupBuyResponseSchema, await response.body());
      message.products = [];
      const body = Buffer.from(toBinary(GetGroupBuyResponseSchema, message));
      return route.fulfill({ contentType: 'application/proto', body });
    }
    if (method === 'GetEvent') {
      const response = await route.fetch();
      const message = fromBinary(GetEventResponseSchema, await response.body());
      message.items = [];
      message.discounts = [];
      const body = Buffer.from(toBinary(GetEventResponseSchema, message));
      return route.fulfill({ contentType: 'application/proto', body });
    }
    return route.fulfill({ contentType: 'application/proto', body: Buffer.alloc(0) });
  });
}

test('every page loading, empty, failing and not found', async ({ browser, baseURL }) => {
  test.setTimeout(1_800_000);
  const seen: Record<string, unknown>[] = [];
  for (const entry of ROUTES) {
    const states: State[] = ['loading', 'empty', 'error'];
    if (entry.route.includes(':')) states.push('notfound');
    for (const state of states) {
      for (const [width, height] of WIDTHS) {
        const page = await pageOf(browser, baseURL, entry.who);
        await page.setViewportSize({ width, height });
        await fake(page, state);
        await page.goto(entry.url());
        // Past the 300 ms before a skeleton shows; failures may be retried.
        await page.waitForTimeout(state === 'loading' ? 900 : 1200);
        await shoot(page, `states/${entry.slug}-${state}-${width}.png`, width, height);
        const main = page.locator('main').first();
        const text = (await main.count()) ? await main.innerText() : '';
        seen.push({
          route: entry.route,
          state,
          width,
          path: pathOf(page),
          skeletons: await page.locator('ui-skeleton').count(),
          overflow: await overflowOf(page),
          text: text.replace(/\s*\n\s*/g, ' | ').trim(),
        });
        await page.close();
      }
    }
  }
  writeFileSync(`${OUT}/states.json`, JSON.stringify(seen, null, 2));
  console.log(`state screenshots: ${seen.length}`);
});

/** From the product list through pickup and contact to the confirm step, nothing sent. */
async function toConfirm(page: Page): Promise<void> {
  await page.getByRole('button', { name: /^下一步/ }).click();
  await page.waitForURL(/\/checkout$/);
  await page.getByRole('button', { name: '確認訂單內容' }).click();
  await page.waitForURL(/\/confirm$/);
}

test('the canvases without a route of their own', async ({ browser, baseURL }) => {
  test.setTimeout(300_000);
  const extras: [string, Who, () => string, ((page: Page) => Promise<void>)?][] = [
    ['home-guest', 'guest', () => '/'],
    ['shop-closed-ordered', 'user4', () => `/g/${ids.closed}`],
    ['order-closed', 'user4', () => `/g/${ids.closed}/order`],
    ['order-pickup-later', 'user4', () => `/g/${ids.late}/order`],
    ['event-locked', 'user4', () => `/e/${ids.lockedEvent}`],
    ['event-registered', 'user2', () => `/e/${ids.e}`],
    [
      'event-qr',
      'user2',
      () => `/e/${ids.e}`,
      (p) => p.getByRole('button', { name: '報到 QR' }).click(),
    ],
    [
      'costs-reprice',
      'organizer1',
      () => `/manage/g/${ids.g}/costs`,
      (p) => p.getByRole('button', { name: '以目前匯率重新計價所有訂單' }).click(),
    ],
    [
      'deliver-overseas',
      'organizer1',
      () => `/manage/g/${ids.g}/orders/${ids.order}/deliver`,
      (p) => p.getByRole('button', { name: '他在海外直接拿貨？' }).click(),
    ],
    // user2 has reported the whole amount, which nobody has confirmed yet.
    ['pay-again', 'user2', () => `/g/${ids.g}/order/pay`],
    [
      'deliver-pending',
      'organizer1',
      () => `/manage/g/${ids.g}/orders/${ids.reported}/deliver`,
      (p) => p.getByRole('button', { name: '記一筆收款' }).click(),
    ],
    [
      'confirm-edit',
      'user2',
      () => `/g/${ids.g}`,
      async (p) => {
        await p.getByRole('button', { name: '增加 東京香蕉蛋糕' }).click();
        await toConfirm(p);
      },
    ],
    // user4's only product down to 0: sending this cancels the order.
    [
      'confirm-emptied',
      'user4',
      () => `/g/${ids.late}`,
      async (p) => {
        const minus = p.getByRole('button', { name: /^減少 / }).first();
        await minus.click();
        await minus.click();
        await toConfirm(p);
      },
    ],
  ];
  for (const [name, who, url, open] of extras) {
    for (const [width, height] of WIDTHS) {
      const page = await pageOf(browser, baseURL, who);
      await page.setViewportSize({ width, height });
      await page.goto(url());
      await settle(page);
      if (open) {
        await open(page);
        await settle(page);
      }
      // A dialog is as high as the window, so those keep the normal height.
      if (await page.getByRole('dialog').count()) {
        await page.screenshot({ path: `${OUT}/extra/${name}-${width}.png` });
      } else await shoot(page, `extra/${name}-${width}.png`, width, height);
      await page.close();
    }
  }
});
