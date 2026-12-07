import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';

// Work item 1-11: walks /login, /me and /me/tokens and saves one screenshot of
// each at 390 and 1360 width under e2e/screenshots/. Needs the API started
// with BUYGO_DEV_LOGIN=true (the page signs in through /auth/dev/login) and
// `npm start` running.
for (const [width, height] of [
  [390, 844],
  [1360, 900],
]) {
  test(`1-11 login, profile and tokens at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    // Grow the window to the page's height so the fixed bottom nav lands at the
    // bottom of the picture instead of in the middle of a full-page capture.
    const shot = async (name: string) => {
      // From the top: resizing while scrolled would repeat the page's start below.
      await page.evaluate(() => window.scrollTo(0, 0));
      const full = await page.evaluate(() => document.documentElement.scrollHeight);
      await page.setViewportSize({ width, height: Math.max(height, full) });
      await page.screenshot({ path: `e2e/screenshots/1-11-${name}-${width}.png` });
      await page.setViewportSize({ width, height });
    };

    // /login as a guest: the enabled providers, then the dev-login block.
    await page.goto('/login?redirect=%2Fme');
    await expect(page.getByRole('link', { name: '用 Discord 登入' })).toHaveAttribute(
      'href',
      '/auth/discord/start?redirect=%2Fme',
    );
    await expect(page.getByRole('link', { name: '用 LINE 登入' })).toBeVisible();
    await expect(page.getByRole('link', { name: '用 Google 登入' })).toBeVisible();
    await expect(page.getByRole('heading', { name: '開發用假登入' })).toBeVisible();
    await shot('login');
    expect(await seriousViolations(page)).toEqual([]);

    // An error code is explained once and then leaves the address.
    await page.goto('/login?error=provider_denied&redirect=%2Fme');
    await expect(page.locator('ui-alert')).toContainText('取消了授權');
    await expect(page).not.toHaveURL(/error=/);

    // Sign in through the dev login as an organizer; the redirect lands on /me.
    await page.getByLabel('名稱').fill('organizer1');
    await page.getByLabel('身分').selectOption({ label: '主辦人' });
    await page.getByRole('link', { name: '假登入' }).click();
    await expect(page.getByRole('heading', { name: '個人', level: 1 })).toBeVisible();

    // /me
    await expect(page.getByTestId('user-id')).not.toBeEmpty();
    await expect(page.getByText('主辦人要替你建立訂單時會跟你要這個')).toBeVisible();
    await expect(
      page.getByRole('navigation', { name: '個人頁連結' }).getByRole('link', { name: '存取權杖' }),
    ).toBeVisible();
    const pageLinks = page.getByRole('navigation', { name: '個人頁連結' });
    await expect(pageLinks.getByRole('link', { name: '我經營的' })).toBeVisible();
    await shot('profile');
    expect(await seriousViolations(page)).toEqual([]);

    // /me/tokens: create one; the plaintext shows once.
    await page
      .getByRole('navigation', { name: '個人頁連結' })
      .getByRole('link', { name: '存取權杖' })
      .click();
    await expect(page.getByRole('heading', { name: '存取權杖', level: 1 })).toBeVisible();
    await page.getByLabel('名稱（用途）').fill('整理東京團的商品清單');
    await page.getByRole('button', { name: '產生' }).click();
    await expect(page.getByTestId('plaintext')).not.toBeEmpty();
    await expect(page.getByText('離開後就看不到了')).toBeVisible();
    await expect(page.getByText('權杖等同你本人，不要貼到聊天室')).toBeVisible();
    await shot('tokens');
    expect(await seriousViolations(page)).toEqual([]);

    // Leaving and coming back: the token is listed, the plaintext is gone.
    await page.getByRole('link', { name: '個人', exact: true }).first().click();
    await page
      .getByRole('navigation', { name: '個人頁連結' })
      .getByRole('link', { name: '存取權杖' })
      .click();
    await expect(page.getByTestId('plaintext')).toHaveCount(0);
    await expect(page.getByText('整理東京團的商品清單').first()).toBeVisible();
  });
}
