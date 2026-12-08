import { expect, test, type APIRequestContext, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 2-13: the manager-invite page. 甲 (organizer) makes a group buy and
// an invite through the RPCs. 乙 (a plain user, in his own browser context)
// opens the link: the page asks 「接受管理員邀請？」, names the group buy and
// 甲 as the inviter, and sits centered in a card. After 接受 he lands on the
// group buy's settings page, where the title shows, and the same link now
// says it is no longer valid, with only 回首頁 left to press. A signed-out visitor is
// sent to the login page with a way back, and a user who is not an organizer
// has no 開新團購 entry and is turned away from /manage/g/new.
// Needs the API started with APP_ENV=development and BUYGO_DEV_LOGIN=true, and `npm start`.

const TITLE = '2-13 邀請測試團購';
const EXPIRED = '這個邀請連結已經失效，請向主辦人要一個新的';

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

test('2-13 accepting a manager invite', async ({ page, browser, baseURL }) => {
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const stamp = Date.now();

  // 甲 makes a group buy and an invite.
  await signIn(page, `甲-${stamp}`, 'organizer');
  const groupBuyId = (
    await rpc(page.request, origin, 'GroupBuyService/CreateGroupBuy', {
      settings: {
        title: TITLE,
        sourceCurrency: 'JPY',
        exchangeRate: '0.22',
        payment: { cashEnabled: true },
        pickupOptions: [{ type: 'PICKUP_TYPE_SELF', fee: 0 }],
      },
    })
  ).groupBuy.id as string;
  const { token } = await rpc(page.request, origin, 'GroupBuyService/CreateManagerInvite', {
    groupBuyId,
  });
  const link = `/invite/${token}`;

  // A signed-out visitor is sent to the login page and told where to come back to.
  const guestContext = await browser.newContext({ baseURL });
  const guest = await guestContext.newPage();
  await guest.goto(link);
  await expect(guest).toHaveURL(/\/login\?redirect=/);
  expect(new URL(guest.url()).searchParams.get('redirect')).toBe(link);
  await guestContext.close();

  // 乙 opens the link in his own context.
  const otherContext = await browser.newContext({ baseURL });
  const other = await otherContext.newPage();
  await other.setViewportSize({ width: 390, height: 844 });
  await signIn(other, `乙-${stamp}`, 'user');
  await other.goto(link);
  await expect(other.getByRole('heading', { name: '接受管理員邀請？', level: 1 })).toBeVisible();
  await expect(other.getByText(`甲-${stamp} 邀請你成為「${TITLE}」的管理員。`)).toBeVisible();
  await expect(other.getByText('接受後你會成為這個團購的管理員')).toBeVisible();
  await expect(other.getByRole('button', { name: '接受' })).toBeVisible();
  await expect(other.getByRole('link', { name: '取消' })).toBeVisible();
  expect(await seriousViolations(other)).toEqual([]);
  await other.screenshot({ path: 'e2e/screenshots/2-13-invite.png' });

  // 接受 lands on the group buy's settings page with its title in the header.
  await other.getByRole('button', { name: '接受' }).click();
  await expect(other).toHaveURL(new RegExp(`/manage/g/${groupBuyId}/settings$`));
  await expect(other.getByRole('heading', { name: TITLE, level: 1 })).toBeVisible();

  // The same link no longer works: the page says so from the start, with
  // no 接受 button and a single 回首頁 link.
  await other.goto(link);
  await expect(other.locator('p[role="alert"]')).toHaveText(EXPIRED);
  await expect(other.getByRole('button', { name: '接受' })).toHaveCount(0);
  await expect(other.getByRole('link', { name: '回首頁' })).toHaveAttribute('href', '/');
  await expect(other.getByRole('link', { name: '取消' })).toHaveCount(0);
  await expect(other).toHaveURL(new RegExp(`${link}$`));
  expect(await seriousViolations(other)).toEqual([]);
  await other.screenshot({ path: 'e2e/screenshots/2-13-expired.png' });

  // 乙 manages a group buy now but is not an organizer: no 開新團購, and the
  // address itself sends him back to /manage.
  await other.goto('/manage');
  await expect(other.getByText(TITLE)).toBeVisible();
  await expect(other.getByRole('link', { name: '開新團購' })).toHaveCount(0);
  await other.goto('/manage/g/new');
  await expect(other).toHaveURL(/\/manage$/);
  await otherContext.close();

  // A user who manages nothing cannot open /manage at all.
  const plainContext = await browser.newContext({ baseURL });
  const plain = await plainContext.newPage();
  await signIn(plain, `丙-${stamp}`, 'user');
  await plain.goto('/manage/g/new');
  await expect(plain).toHaveURL(/\/$/);
  await plainContext.close();
});
