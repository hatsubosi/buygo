import { expect, test } from '@playwright/test';

// What the production site must answer, without logging in or writing anything:
//   BASE_URL=https://<domain> npm run e2e
// SITE_PROXY=cloudflare also expects the answers to come through Cloudflare.
// LOGINS=google,line is for a site that does not offer all three.
// The end-to-end flows need the fake login, so they never run there.

// Where each login button must send the browser.
const AUTHORIZE: Record<string, string> = {
  discord: 'https://discord.com',
  line: 'https://access.line.me',
  google: 'https://accounts.google.com',
};

const logins = process.env['LOGINS']?.split(',') ?? Object.keys(AUTHORIZE);
const unknown = logins.filter((login) => !(login in AUTHORIZE));
if (unknown.length > 0) throw new Error(`LOGINS: unknown login "${unknown.join(', ')}"`);

const proxy = process.env['SITE_PROXY'];
if (proxy && proxy !== 'cloudflare') throw new Error(`SITE_PROXY: unknown proxy "${proxy}"`);

test('the home page answers 200 and shows its heading', async ({ page }) => {
  const response = await page.goto('/');
  expect(response?.status()).toBe(200);
  await expect(page).toHaveTitle('首頁・BuyGo');
  // Shown only once the group buys and events have loaded from the API.
  await expect(page.getByRole('heading', { level: 1, name: /現在開放|沒有開放中/ })).toBeVisible();
});

test(`the logins are ${logins.join(', ')} and the fake login is off`, async ({ request }) => {
  const response = await request.get('/auth/providers');
  expect(response.status()).toBe(200);
  const body = await response.json();
  expect(body.dev_login).toBe(false);
  expect([...body.providers].sort()).toEqual([...logins].sort());
});

test('the fake login does not exist', async ({ request }) => {
  const response = await request.get('/auth/dev/login', { maxRedirects: 0 });
  expect(response.status()).toBe(404);
});

for (const provider of logins) {
  const origin = AUTHORIZE[provider];
  test(`the ${provider} login goes to ${origin}`, async ({ request }) => {
    const response = await request.get(`/auth/${provider}/start`, { maxRedirects: 0 });
    expect(response.status()).toBe(302);
    expect(new URL(response.headers()['location'] ?? '').origin).toBe(origin);
  });
}

// The web server fills the link preview tags into the page (deploy/site.conf).
test('a shared link has a preview picture', async ({ request }) => {
  const response = await request.get(`/g/${crypto.randomUUID()}`);
  expect(response.status()).toBe(200);
  expect(await response.text()).toMatch(/<meta property="og:image" content="https?:\/\/[^"]+"/);
});

if (proxy) {
  // Only Cloudflare adds this header.
  test('the answers come through Cloudflare', async ({ request }) => {
    expect((await request.get('/')).headers()).toHaveProperty('cf-ray');
  });
}

// One address from the web files, one from the API.
for (const path of ['/', '/auth/providers']) {
  test(`${path} carries the security headers`, async ({ request }) => {
    const headers = (await request.get(path)).headers();
    expect(
      Number(/max-age=(\d+)/.exec(headers['strict-transport-security'] ?? '')?.[1]),
    ).toBeGreaterThan(0);
    expect(headers['referrer-policy']).toBe('same-origin');
  });
}
