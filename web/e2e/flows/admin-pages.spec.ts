import { expect, test } from '@playwright/test';
import { pageChecks } from './page-checks';
import { devLogin, resetSeed } from './seed-reset';

// The five pages of 系統管理 and what a press opens on them, in both colour
// sets, on a phone and on a computer. Starts by resetting and re-seeding the
// database (E2E_SEED_RESET) and saves nothing afterwards, so the four runs see
// the same data. In the seed there are eight users, three group buys, one
// event, two rate templates, two spec templates and three announcements.
//
// What is checked on each page is in page-checks.ts.

test.beforeAll(() => {
  resetSeed();
});

for (const theme of ['light', 'dark'] as const) {
  for (const [width, height] of [
    [390, 844],
    [1360, 900],
  ]) {
    test(`the admin's pages at ${width}px, ${theme}`, async ({ browser, baseURL }, testInfo) => {
      test.setTimeout(300_000);
      // No choice is stored, so every page follows the device.
      const context = await browser.newContext({
        baseURL,
        viewport: { width, height },
        colorScheme: theme,
        timezoneId: 'Asia/Taipei',
      });
      const page = await context.newPage();
      const { check, open } = pageChecks(page, testInfo, theme);
      const tabs = page.getByRole('navigation', { name: '系統管理分頁' });
      const closeDialog = async () => {
        await page.keyboard.press('Escape');
        await expect(page.getByRole('dialog')).toHaveCount(0);
      };

      await devLogin(page, 'admin', 'sysadmin');

      // 使用者: the list, one filter, and the question before a suspension (answered with 取消).
      await open('/admin/users', 'users', '系統管理');
      await expect(tabs.getByRole('link', { name: '使用者' })).toHaveAttribute(
        'aria-current',
        'page',
      );
      await expect(page.getByTestId('user-organizer1')).toBeVisible();
      await page
        .getByRole('group', { name: '篩選使用者' })
        .getByRole('button', { name: '主辦人' })
        .click();
      await expect(page.getByTestId('user-user1')).toHaveCount(0);
      await expect(page.getByTestId('user-organizer1')).toBeVisible();
      await check('users-organizers', '系統管理');
      await page.getByRole('button', { name: '停權：organizer2' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
      await check('users-suspend', undefined, 'dialog');
      await page.getByRole('dialog').getByRole('button', { name: '取消' }).click();
      await expect(page.getByRole('dialog')).toHaveCount(0);

      // 所有團購 and 所有活動: a row is the link into management. Moving to
      // another tab puts the focus on the heading.
      await tabs.getByRole('link', { name: '所有團購' }).click();
      await expect(page).toHaveURL(/\/admin\/group-buys$/);
      await expect(page.getByRole('heading', { level: 1 })).toBeFocused();
      await expect(page.getByTestId('item-row').first()).toBeVisible();
      await check('group-buys', '系統管理');
      await expect(
        page.getByTestId('item-row').filter({ hasText: '日本零食團購' }),
      ).toHaveAttribute('href', /^\/manage\/g\//);
      await open('/admin/events', 'events', '系統管理');
      await expect(
        page.getByTestId('item-row').filter({ hasText: '週末桌遊聚會' }),
      ).toHaveAttribute('href', /^\/manage\/e\//);

      // 模板: a row opens its edit form, where 刪除 is. Nothing is saved.
      await open('/admin/templates', 'templates', '系統管理');
      for (const kind of ['rate', 'spec']) {
        await page.locator(`[data-section="${kind}"] button[data-template]`).first().click();
        const dialog = page.getByRole('dialog');
        await expect(dialog.getByRole('button', { name: '刪除' })).toBeVisible();
        await check(`templates-${kind}`, /^編輯/, 'dialog');
        await closeDialog();
      }

      // 公告: a row starts editing it (a sheet on a phone, the panel on a computer).
      await open('/admin/announcements', 'announcements', '系統管理');
      await page.locator('button[data-announcement]').first().click();
      await expect(page.getByRole('button', { name: '刪除' })).toBeVisible();
      // The form is a sheet over the page on a phone, a panel of the page on a computer.
      if (width < 768) await check('announcements-edit', '編輯公告', 'dialog');
      else await check('announcements-edit', '系統管理');

      await context.close();
    });
  }
}
