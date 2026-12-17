import { expect, test } from '@playwright/test';

// What the production site must answer, without logging in or writing anything:
//   BASE_URL=https://<domain> npm run e2e
// The end-to-end flows need the fake login, so they never run there.

// Where each login button must send the browser.
const AUTHORIZE: Record<string, string> = {
  discord: 'https://discord.com',
  line: 'https://access.line.me',
  google: 'https://accounts.google.com',
};

test('the home page answers 200 and shows its heading', async ({ page }) => {
  const response = await page.goto('/');
  expect(response?.status()).toBe(200);
  await expect(page).toHaveTitle('首頁・BuyGo');
  // Shown only once the group buys and events have loaded from the API.
  await expect(page.getByRole('heading', { level: 1, name: /開放中/ })).toBeVisible();
});

test('the three logins are on and the fake login is off', async ({ request }) => {
  const response = await request.get('/auth/providers');
  expect(response.status()).toBe(200);
  const body = await response.json();
  expect(body.dev_login).toBe(false);
  expect([...body.providers].sort()).toEqual(Object.keys(AUTHORIZE).sort());
});

test('the fake login does not exist', async ({ request }) => {
  const response = await request.get('/auth/dev/login', { maxRedirects: 0 });
  expect(response.status()).toBe(404);
});

for (const [provider, origin] of Object.entries(AUTHORIZE)) {
  test(`the ${provider} login goes to ${origin}`, async ({ request }) => {
    const response = await request.get(`/auth/${provider}/start`, { maxRedirects: 0 });
    expect(response.status()).toBe(302);
    expect(new URL(response.headers()['location'] ?? '').origin).toBe(origin);
  });
}

// Only Cloudflare adds this header, so the site is behind its proxy.
test('the answers come through Cloudflare', async ({ request }) => {
  expect((await request.get('/')).headers()).toHaveProperty('cf-ray');
});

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
