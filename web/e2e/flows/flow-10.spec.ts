import { execSync } from 'node:child_process';
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openEventId, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 10: the notifications. Confirming an address, the letters
// about payments, the unsubscribe link and the Discord channel messages.
// Starts by resetting and re-seeding the database (E2E_SEED_RESET). The first
// test needs a stack with mail and channels on that sends to
// outbox-receiver.mjs: E2E_OUTBOX_DIR names the folder the receiver writes to,
// and E2E_OUTBOX_DUE is a shell command that makes what is delayed due at once
// (e2e/README.md). The second test is for a stack with both off.

const outbox = process.env['E2E_OUTBOX_DIR'] ?? '';
const PHONE = { width: 390, height: 844 };

interface Letter {
  headers: Record<string, string>;
  body: string;
}

interface Post {
  path: string;
  body: { content: string; allowed_mentions: { parse: string[] } };
}

/** RFC 2047 words, as a sender splits a long header into several of them. */
function decodeWords(value: string): string {
  return value.replace(/=\?utf-8\?b\?[^?]*\?=(\s*=\?utf-8\?b\?[^?]*\?=)*/gi, (run) =>
    Buffer.concat(
      [...run.matchAll(/\?b\?([^?]*)\?=/gi)].map((word) => Buffer.from(word[1], 'base64')),
    ).toString('utf8'),
  );
}

/** The letter in one of the receiver's files, its folded and encoded headers read. */
function readLetter(text: string): Letter {
  const end = text.indexOf('\n\n');
  const headers: Record<string, string> = {};
  for (const line of text
    .slice(0, end)
    .replace(/\n[ \t]+/g, ' ')
    .split('\n')) {
    const colon = line.indexOf(':');
    headers[line.slice(0, colon).toLowerCase()] = decodeWords(line.slice(colon + 1).trim());
  }
  return { headers, body: text.slice(end + 2) };
}

const taken = new Set<string>();

/** The receiver's files of a kind that no step has read yet. */
function unread(kind: 'mail.txt' | 'post.json'): string[] {
  return readdirSync(outbox)
    .filter((f) => !f.startsWith('.') && f.endsWith(kind) && !taken.has(f))
    .sort();
}

/** Waits for the sending loop, which runs once a minute. */
async function arrive<T>(
  kind: 'mail.txt' | 'post.json',
  read: (text: string) => T,
  wanted: (item: T) => boolean,
  what: string,
): Promise<T> {
  let found: T | undefined;
  await expect
    .poll(
      () => {
        for (const file of unread(kind)) {
          const item = read(readFileSync(path.join(outbox, file), 'utf8'));
          if (wanted(item)) {
            taken.add(file);
            found = item;
            return true;
          }
        }
        return false;
      },
      { message: what, timeout: 90_000, intervals: [1_000] },
    )
    .toBe(true);
  return found as T;
}

const letterTo = (address: string, subject: string) =>
  arrive(
    'mail.txt',
    readLetter,
    (l) => l.headers['to'] === `<${address}>` && l.headers['subject'] === subject,
    `a letter 「${subject}」 to ${address}`,
  );

const nextPost = (what: string) =>
  arrive(
    'post.json',
    (text) => JSON.parse(text) as Post,
    () => true,
    what,
  );

/** Runs E2E_OUTBOX_DUE from the repo root: what waits 10 minutes is due now. */
function makeDue(): void {
  const command = process.env['E2E_OUTBOX_DUE'];
  if (!command) throw new Error('E2E_OUTBOX_DUE is not set; see e2e/README.md.');
  execSync(command, { cwd: path.resolve(process.cwd(), '..'), stdio: 'pipe', timeout: 60_000 });
}

async function rpc(request: APIRequestContext, origin: string, method: string, data: unknown) {
  const res = await request.post(`/api/buygo.v1.${method}`, {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data,
  });
  expect(res.ok(), `${method}: ${await res.text()}`).toBe(true);
  return res.json();
}

async function signedIn(browser: Browser, baseURL: string | undefined, name: string, role: string) {
  const context = await browser.newContext({ baseURL, viewport: { width: 1360, height: 900 } });
  const page = await context.newPage();
  context.setDefaultTimeout(30_000);
  await devLogin(page, name, role);
  return page;
}

async function groupBuyId(request: APIRequestContext, origin: string, title: string) {
  const listed = (
    await rpc(request, origin, 'GroupBuyService/ListManagerGroupBuys', {
      page: { limit: 100, offset: 0 },
    })
  ).groupBuys as { groupBuy: { id: string; settings: { title: string } } }[];
  const found = listed.find((g) => g.groupBuy.settings.title === title);
  if (!found) throw new Error(`${title} is not in the organizer1 list; did the seed run?`);
  return found.groupBuy.id;
}

/** Asks on /me for a letter that confirms `address`. */
async function askToConfirm(page: Page, address: string): Promise<void> {
  await page.goto('/me');
  await expect(page.getByText('你還沒有信箱，填一個並確認後才收得到通知信。')).toBeVisible();
  await page.getByLabel('信箱', { exact: true }).fill(address);
  await page.getByRole('button', { name: '寄確認信到新信箱' }).click();
  await expect(page.getByText(`確認信正在寄往 ${address}`)).toBeVisible();
  await expect(page.getByRole('button', { name: '重寄' })).toBeVisible();
}

/** Opens the link of the confirmation letter to `address` and presses the button. */
async function confirmAddress(page: Page, origin: string, address: string, name: string) {
  const letter = await letterTo(address, '請確認你的信箱');
  expect(letter.headers['auto-submitted']).toBe('auto-generated');
  expect(letter.headers['list-unsubscribe']).toBeUndefined();
  expect(letter.body).not.toContain(name);
  const link = letter.body.match(new RegExp(`${origin}/email/confirm/\\S+`))?.[0];
  expect(link, letter.body).toBeTruthy();
  await page.goto(link ?? '');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('確認信箱');
  expect(await seriousViolations(page)).toEqual([]);
  await page.getByRole('button', { name: '確認信箱' }).click();
  await expect(page.getByText('信箱已確認，之後的通知寄到這裡。')).toBeVisible();
  await page.getByRole('link', { name: '到個人頁' }).click();
  await expect(page.getByText(address)).toBeVisible();
  await expect(page.getByText('已確認', { exact: true })).toBeVisible();
}

const box = (page: Page, which: 'activity' | 'deadline') =>
  page.locator(`input[data-switch="${which}"]`);

/** Presses a switch and loads the page again: what it shows is what is stored. */
async function turn(page: Page, which: 'activity' | 'deadline', on: boolean): Promise<void> {
  const saved = page.waitForResponse(
    (r) => r.url().endsWith('/UpdateNotificationSettings') && r.ok(),
  );
  await box(page, which).setChecked(on);
  await saved;
  await page.reload();
  await expect(box(page, which)).toBeChecked({ checked: on });
}

async function changeStatus(page: Page, segment: string, action: string): Promise<void> {
  await page.locator('#status').getByText(segment, { exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: action }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
}

test('flow 10: addresses, letters and channel messages', async ({ browser, baseURL }) => {
  test.skip(!outbox, 'E2E_OUTBOX_DIR is not set: the stack sends to no receiver (e2e/README.md)');
  test.setTimeout(900_000);
  resetSeed();
  for (const file of [...unread('mail.txt'), ...unread('post.json')]) taken.add(file);
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;

  // In the seed user3 has ordered and paid nothing, and user2's transfer waits.
  const host = await signedIn(browser, baseURL, 'organizer1', 'organizer');
  const member = await signedIn(browser, baseURL, 'user3', 'user');
  const HOST = 'host.flow10@example.com';
  const MEMBER = 'member.flow10@example.org';

  // A new address is used only once the link in its letter is confirmed.
  await askToConfirm(member, MEMBER);
  expect(await seriousViolations(member)).toEqual([]);
  await askToConfirm(host, HOST);
  await confirmAddress(member, origin, MEMBER, 'user3');
  await confirmAddress(host, origin, HOST, 'organizer1');

  // Orders and management are on by default, the deadline reminder is off.
  await expect(box(member, 'activity')).toBeChecked();
  await expect(box(member, 'deadline')).not.toBeChecked();
  expect(await seriousViolations(member)).toEqual([]);
  await turn(member, 'activity', false);
  await turn(member, 'activity', true);
  await turn(member, 'deadline', true);
  await turn(member, 'deadline', false);

  // 通知還沒付清的人, once a day. A second tab still offers the button.
  const open = await openGroupBuyId(host.request, origin);
  const second = await host.context().newPage();
  await second.goto(`/manage/g/${open}/payments`);
  await expect(second.getByTestId('remind-unpaid')).toBeEnabled();
  await host.goto(`/manage/g/${open}/payments`);
  await host.getByTestId('remind-unpaid').click();
  await expect(host.getByText('會寄通知信給 1 人')).toBeVisible();
  await expect(host.getByTestId('remind-unpaid')).toBeDisabled();
  await expect(host.getByText('24 小時內已通知過')).toBeVisible();
  expect(await seriousViolations(host)).toEqual([]);
  await second.getByTestId('remind-unpaid').click();
  await expect(second.getByText('24 小時內已經通知過')).toBeVisible();
  await second.close();
  const reminder = await letterTo(MEMBER, '「日本零食團購」有款項要補');
  expect(reminder.body).toMatch(/目前應補 NT\$[\d,]+。付完請到網站回報。/);
  expect(reminder.body).not.toContain('user3');

  // A member reports a payment: the organizer is asked on the home page and by letter.
  await member.goto(`/g/${open}/order`);
  await member.getByRole('link', { name: '回報付款' }).filter({ visible: true }).first().click();
  await member.getByLabel('你的轉帳帳號後五碼').fill('12345');
  await member.getByRole('button', { name: '送出，等待確認' }).click();
  await expect(member).toHaveURL(new RegExp(`/g/${open}/order$`));

  await host.goto('/');
  const todo = host.getByRole('link', { name: /2 筆付款待確認/ });
  await expect(todo).toHaveAttribute('href', `/manage/g/${open}/payments`);
  makeDue();
  const waiting = await letterTo(HOST, '「日本零食團購」有付款待確認');
  expect(waiting.body).toContain('有 2 筆付款待確認。');
  expect(waiting.body).toContain(`${origin}/manage/g/${open}/payments`);

  await todo.click();
  const reviewed = host.waitForResponse((r) => r.url().endsWith('/ConfirmPayment') && r.ok());
  await host.getByRole('button', { name: /^確認 user3 的 NT\$/ }).click();
  await reviewed;
  makeDue();
  const confirmed = await letterTo(MEMBER, '「日本零食團購」付款已確認');
  expect(confirmed.body).toMatch(/你回報的 NT\$[\d,]+ 付款已確認。/);
  expect(confirmed.body).toContain(`${origin}/g/${open}/order`);

  // The unsubscribe link of that letter works without signing in, on a press.
  // The List-Unsubscribe header is only sent for an https site.
  const off = reminder.body.match(new RegExp(`${origin}/notifications/off/\\S+/activity`))?.[0];
  expect(off, reminder.body).toBeTruthy();
  expect(reminder.headers['list-unsubscribe']).toBe(
    origin.startsWith('https:') ? `<${off}>` : undefined,
  );
  const stranger = await (await browser.newContext({ baseURL, viewport: PHONE })).newPage();
  await stranger.goto(off ?? '');
  await expect(stranger.getByRole('heading', { level: 1 })).toHaveText('關閉通知信');
  await expect(
    stranger.getByText('不再寄訂單、報名與經營的通知信給你？之後可以在個人頁重新開啟。'),
  ).toBeVisible();
  expect(await seriousViolations(stranger)).toEqual([]);
  await member.goto('/me');
  await expect(box(member, 'activity')).toBeChecked();
  await stranger.getByRole('button', { name: '關閉通知信' }).click();
  await expect(
    stranger.getByText('已關閉訂單、報名與經營的通知信。之後可以在個人頁重新開啟。'),
  ).toBeVisible();
  await member.goto('/me');
  await expect(box(member, 'activity')).not.toBeChecked();

  // The channel address of a group buy: saved, never shown or sent back.
  const draft = await groupBuyId(host.request, origin, '韓國泡麵特賣（草稿）');
  const token = 'flow10-made-up-token-'.padEnd(64, 'x');
  const webhook = `https://discord.com/api/webhooks/123456789012345678/${token}`;
  const bodies: Promise<boolean>[] = [];
  host.on('response', (response) => {
    bodies.push(
      response
        .body()
        .then((b) => b.includes(token))
        .catch(() => false),
    );
  });
  await host.goto(`/manage/g/${draft}/settings`);
  await host.locator('#discord summary').click();
  const block = host.locator('#discord');
  const state = block.getByTestId('webhook-state');
  await expect(state).toHaveText('還沒設定');
  await expect(block.getByRole('button', { name: '清除' })).toHaveCount(0);
  const address = block.getByLabel('Webhook 網址');
  await address.fill(webhook);
  await block.getByRole('button', { name: '儲存網址' }).click();
  await expect(state).toHaveText('已設定');
  await expect(address).toHaveValue('');
  expect(await host.content()).not.toContain(token);

  // A test message goes to the stored address.
  await block.getByRole('button', { name: '試發一則' }).click();
  const tried = await nextPost('the test message');
  expect(tried.path).toBe('/api/webhooks/123456789012345678');
  expect(tried.body.content).toContain('試發，');
  await expect(host.getByText('已發到頻道')).toBeVisible();

  // Only signed-in people read the page, yet the channel is told.
  const warning = block.getByText('這一頁只有登入的人看得到，但頻道裡的人仍會看到名稱和連結。');
  await expect(warning).toHaveCount(0);
  await host.locator('#visibility summary').click();
  await host.getByRole('radio', { name: '登入的人（要有連結，不在首頁）' }).check();
  await host.getByRole('button', { name: '儲存', exact: true }).click();
  await expect(warning).toBeVisible();
  expect(await seriousViolations(host)).toEqual([]);

  await block.getByRole('button', { name: '清除' }).click();
  await expect(state).toHaveText('還沒設定');
  await address.fill(webhook);
  await block.getByRole('button', { name: '儲存網址' }).click();
  await expect(state).toHaveText('已設定');
  await host.reload();
  await host.locator('#discord summary').click();
  await expect(state).toHaveText('已設定');
  await expect(address).toHaveValue('');
  expect(await host.content()).not.toContain(token);
  expect((await Promise.all(bodies)).filter(Boolean)).toEqual([]);
  host.removeAllListeners('response');

  await changeStatus(host, '開放中', '改成開放中');
  makeDue();
  const opened = await nextPost('the post that the group buy opened');
  expect(opened.path).toBe('/api/webhooks/123456789012345678');
  expect(opened.body).toEqual({
    content: `開放下單了：韓國泡麵特賣（草稿）\n${origin}/g/${draft}`,
    allowed_mentions: { parse: [] },
  });
  await changeStatus(host, '已截止', '改成已截止');
  makeDue();
  const closed = await nextPost('the post that the group buy closed');
  expect(closed.body.content).toBe(`團購已截止：韓國泡麵特賣（草稿）\n${origin}/g/${draft}`);

  // An event's settings have the same block.
  await host.goto(`/manage/e/${await openEventId(host.request, origin)}/settings`);
  await host.locator('#discord summary').click();
  await expect(host.locator('#discord').getByTestId('webhook-state')).toHaveText('還沒設定');
  await expect(host.locator('#discord').getByLabel('Webhook 網址')).toBeVisible();

  // An archived group buy has neither the channel nor the reminder.
  const old = await groupBuyId(host.request, origin, '冬季東京藥妝（已截止）');
  await host.goto(`/manage/g/${old}/payments`);
  await expect(host.getByTestId('remind-unpaid')).toBeVisible();
  await rpc(host.request, origin, 'GroupBuyService/UpdateGroupBuyStatus', {
    id: old,
    status: 'LIFECYCLE_STATUS_ARCHIVED',
  });
  await host.reload();
  await expect(host.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(host.locator('ui-skeleton')).toHaveCount(0);
  await expect(host.getByTestId('remind-unpaid')).toHaveCount(0);
  await host.goto(`/manage/g/${old}/settings`);
  await expect(host.getByText('已封存', { exact: true }).first()).toBeVisible();
  await expect(host.locator('#discord')).toHaveCount(0);
});

test('flow 10: a site without mail or channels', async ({ browser, baseURL }) => {
  test.skip(!!outbox, 'E2E_OUTBOX_DIR is set: the stack sends mail');
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  const host = await signedIn(browser, baseURL, 'organizer1', 'organizer');
  const { me } = await rpc(host.request, origin, 'UserService/GetMe', {});
  test.skip(!!me.mailEnabled, 'this site sends mail');

  await host.goto('/me');
  await expect(host.getByText('這個網站沒有開啟寄信。')).toBeVisible();
  await expect(host.locator('input[data-switch]')).toHaveCount(0);
  await expect(host.getByRole('button', { name: '寄確認信到新信箱' })).toHaveCount(0);
  expect(await seriousViolations(host)).toEqual([]);

  const open = await openGroupBuyId(host.request, origin);
  await host.goto(`/manage/g/${open}/payments`);
  await expect(host.getByRole('button', { name: /^確認 user2 的/ })).toBeVisible();
  await expect(host.getByTestId('remind-unpaid')).toHaveCount(0);

  await host.goto(`/manage/g/${open}/settings`);
  await expect(host.locator('#status')).toBeVisible();
  await expect(host.locator('#discord')).toHaveCount(0);
});
