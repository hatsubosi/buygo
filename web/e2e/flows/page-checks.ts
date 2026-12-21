import { expect, type Page, type TestInfo } from '@playwright/test';
import { seriousViolations } from '../a11y';

/** How far the end of the page's content reaches under a bar fixed to the bottom, in px. */
function coveredAtTheEnd(page: Page): Promise<number> {
  return page.evaluate(() => {
    window.scrollTo(0, document.documentElement.scrollHeight);
    const fixed = (el: Element) => getComputedStyle(el).position === 'fixed';
    const underFixed = (el: Element) => {
      for (let e: Element | null = el; e; e = e.parentElement) if (fixed(e)) return true;
      return false;
    };
    const bars = Array.from(document.querySelectorAll('body *')).filter((el) => {
      const r = el.getBoundingClientRect();
      return fixed(el) && r.height > 0 && r.height < innerHeight / 2 && r.bottom >= innerHeight - 1;
    });
    if (bars.length === 0) return 0;
    const top = Math.min(...bars.map((el) => el.getBoundingClientRect().top));
    const texts = Array.from(document.querySelectorAll('main *')).filter(
      (el) =>
        !underFixed(el) &&
        el.getClientRects().length > 0 &&
        // What a folded part holds keeps its boxes while it is not drawn.
        el.checkVisibility() &&
        Array.from(el.childNodes).some(
          (n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim(),
        ),
    );
    const end = Math.max(0, ...texts.map((el) => el.getBoundingClientRect().bottom));
    return Math.max(0, Math.round(end - top));
  });
}

/**
 * Waits until what was moving has arrived: a dialog fading in or a part
 * unfolding is half drawn until then, and a picture or a contrast check of it
 * says nothing. Motion that never ends (the pulse of a placeholder) is not waited for.
 */
async function settled(page: Page): Promise<void> {
  await page.evaluate(async () => {
    const ending = document
      .getAnimations()
      .filter((a) => Number.isFinite(a.effect?.getComputedTiming().endTime));
    await Promise.allSettled(ending.map((a) => a.finished));
  });
}

/**
 * Which heading names what is on screen: the page's `h1`, the `h2` of a page
 * under a frame that holds the `h1`, or the title of an open dialog (which
 * hides the page behind it, headings included, from assistive technology).
 */
export type Heading = 'page' | 'under-a-frame' | 'dialog';

/**
 * What the walks check on every page they open: the colour set follows the
 * device, the page has its heading (so it is not a not-found card, an error
 * or a page still loading), nothing scrolls sideways, a bar fixed to the
 * bottom does not cover the end of the page, and axe finds nothing serious.
 * A full-page picture of each, taken once nothing is moving, goes to the
 * test's output folder.
 */
export function pageChecks(page: Page, testInfo: TestInfo, theme: 'light' | 'dark') {
  const headingOf = (which: Heading) =>
    which === 'page'
      ? page.getByRole('heading', { level: 1 })
      : which === 'dialog'
        ? page.getByRole('dialog').getByRole('heading').first()
        : page.locator('h2[data-page-heading]');
  const check = async (name: string, heading?: string | RegExp, which: Heading = 'page') => {
    const title = headingOf(which);
    await expect(title, name).toBeVisible();
    if (heading) await expect(title, name).toHaveText(heading);
    await expect(page.locator('ui-skeleton'), name).toHaveCount(0);
    await expect(page.locator('ui-not-found, ui-load-error'), name).toHaveCount(0);
    await expect(page.locator('html'), name).toHaveAttribute('data-theme', theme);
    await settled(page);
    await page.screenshot({ path: testInfo.outputPath(`${name}.png`), fullPage: true });
    const sideways = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(sideways, `${name}: sideways scroll`).toBe(0);
    expect(await seriousViolations(page), name).toEqual([]);
    expect(await coveredAtTheEnd(page), `${name}: covered by the bottom bar`).toBe(0);
  };
  const open = async (
    path: string,
    name: string,
    heading?: string | RegExp,
    which: Heading = 'page',
  ) => {
    await page.goto(path);
    await check(name, heading, which);
  };
  return { check, open, headingOf };
}
