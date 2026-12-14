import { expect, test } from '@playwright/test';

import { seriousViolations } from '../a11y';

// Work item 7-6a: the privacy and terms pages, read by a guest. They are
// reached from the bottom of the home page and of the login page, the contact
// address is the API's BUYGO_CONTACT_URL, and nothing needs signing in.
// Screenshots at 390 and 1360 go to e2e/screenshots/7-6a/.
// Needs the API started with APP_ENV=development, BUYGO_DEV_LOGIN=true and
// BUYGO_CONTACT_URL set to any https address, and `npm start`.

const PAGES = [
  { link: '隱私權政策', path: '/privacy', name: 'privacy' },
  { link: '服務條款', path: '/terms', name: 'terms' },
];

for (const width of [390, 1360]) {
  test(`a guest reads the privacy and terms pages at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const from of ['/', '/login']) {
      for (const p of PAGES) {
        await page.goto(from);
        const footer = page.getByRole('navigation', { name: '網站資訊' });
        await expect(footer).toBeVisible();
        if (p.name === 'privacy') {
          await page.waitForLoadState('networkidle');
          await page.screenshot({
            path: `e2e/screenshots/7-6a/${from === '/' ? 'home' : 'login'}-${width}.png`,
            fullPage: true,
          });
          expect(await seriousViolations(page)).toEqual([]);
        }
        await footer.getByRole('link', { name: p.link }).click();
        await expect(page).toHaveURL(p.path);
        await expect(page).toHaveTitle(`${p.link}・BuyGo`);
        await expect(page.getByRole('heading', { level: 1, name: p.link })).toBeFocused();
      }
    }
    for (const p of PAGES) {
      await page.goto(p.path);
      await expect(page.getByRole('link', { name: /聯絡本站的經營者/ })).toHaveAttribute(
        'href',
        /^https:\/\//,
      );
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(overflow).toBeLessThanOrEqual(0);
      expect(await seriousViolations(page)).toEqual([]);
      await page.screenshot({
        path: `e2e/screenshots/7-6a/${p.name}-${width}.png`,
        fullPage: true,
      });
    }
  });
}
