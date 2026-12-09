import { expect, test } from '@playwright/test';
import { seriousViolations } from '../a11y';
import { devLogin, openGroupBuyId, resetSeed } from './seed-reset';

// End-to-end flow 2 (work item 4-14): organizer1 moves a batch to 海外抵達
// where one spec arrives short, then the overview shows the split. Starts by
// resetting and re-seeding the database (E2E_SEED_RESET). In the seed, 下單完成
// holds 白巧克力 2, 香蕉蛋糕 1, 海鮮 1 and 蒸氣眼罩 1; 白巧克力 arrives 1 of 2.

test('flow 2: a batch advance where one spec arrives short', async ({ page, baseURL }) => {
  test.setTimeout(180_000);
  resetSeed();
  const origin = new URL(baseURL ?? 'http://localhost:4200').origin;
  await page.setViewportSize({ width: 1360, height: 900 });
  await devLogin(page, 'organizer1', 'organizer');
  const id = await openGroupBuyId(page.request, origin);

  // The overview before: 白巧克力 is all at 下單完成.
  await page.goto(`/manage/g/${id}/progress`);
  await expect(page.getByRole('heading', { level: 2, name: '到貨進度' })).toBeVisible();
  const row = page
    .locator('[data-testid="progress-table"] tbody tr')
    .filter({ has: page.getByRole('button', { name: '白巧克力', exact: true }) });
  const cells = async () =>
    (await row.locator('td').allTextContents()).map((c) => Number(c.replace('·', '').trim()));
  // 訂購, 未下單, 下單完成, 海外抵達, 海外發送, 國內抵達, 發送完成, 失敗
  await expect.poll(cells).toEqual([2, 0, 2, 0, 0, 0, 0, 0]);
  expect(await seriousViolations(page)).toEqual([]);

  // 下單完成 → 海外抵達, 白巧克力 only 1 of 2.
  await page.getByTestId('batch-link').click();
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress/batch$`));
  const from = page.getByTestId('batch-from');
  const orderedValue = await from.locator('option', { hasText: '下單完成' }).getAttribute('value');
  await from.selectOption(orderedValue ?? '');
  await page.getByTestId('batch-to').selectOption({ label: '海外抵達' });
  const spec = page.locator('tbody[data-spec]').filter({ hasText: '白巧克力' });
  await expect(spec.locator('input.qty')).toHaveValue('2');
  await spec.locator('input.qty').fill('1');
  await expect(spec).toHaveClass(/is-changed/);
  await expect(spec).toContainText('只到 1 件');
  await expect(page.getByText('1 個規格到貨不齊')).toBeVisible();
  await expect(page.getByTestId('sum-moved')).toHaveText('4 件');
  await expect(page.getByTestId('batch-confirm')).toHaveText('確認：4 件改為海外抵達');
  await page.getByTestId('batch-confirm').click();

  // The overview after: one piece moved on, one stays behind.
  await expect(page).toHaveURL(new RegExp(`/manage/g/${id}/progress$`));
  await expect.poll(cells).toEqual([2, 0, 1, 1, 0, 0, 0, 0]);
  expect(await seriousViolations(page)).toEqual([]);
});
