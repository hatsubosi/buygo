import { execSync } from 'node:child_process';
import path from 'node:path';
import { expect, type APIRequestContext, type Page } from '@playwright/test';

/**
 * Empties the database and runs the seed again by executing the shell
 * command in E2E_SEED_RESET from the repo root, so every run
 * starts from the same data. There is no fallback: without the variable the
 * test fails.
 */
export function resetSeed(): void {
  const command = process.env['E2E_SEED_RESET'];
  if (!command) {
    throw new Error(
      'E2E_SEED_RESET is not set. Set it to the command that resets and re-seeds the stack under test, run from the repo root, e.g. ' +
        'E2E_SEED_RESET="docker compose -p <project> --env-file <file> -f deploy/docker-compose.yml run --rm api seed -reset" ' +
        '(see deploy/README.md).',
    );
  }
  // Playwright runs from web/, so the repo root is its parent.
  execSync(command, { cwd: path.resolve(process.cwd(), '..'), stdio: 'pipe', timeout: 120_000 });
}

/** Signs in with the dev login as a seeded user. */
export async function devLogin(page: Page, name: string, role: string): Promise<void> {
  const query = new URLSearchParams({ name, role, redirect: '/' });
  await page.goto(`/auth/dev/login?${query.toString()}`);
  await expect(page).toHaveURL(/\/$/);
}

/** The ID of the seeded 「日本零食團購」, found through the organizer's own list. */
export async function openGroupBuyId(request: APIRequestContext, origin: string): Promise<string> {
  const res = await request.post('/api/buygo.v1.GroupBuyService/ListManagerGroupBuys', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: { page: { limit: 100, offset: 0 } },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const listed = (await res.json()).groupBuys as {
    groupBuy: { id: string; settings: { title: string } };
  }[];
  const found = listed.find((g) => g.groupBuy.settings.title === '日本零食團購');
  if (!found) throw new Error('日本零食團購 is not in the organizer1 list; did the seed run?');
  return found.groupBuy.id;
}

/** The ID of the seeded 「週末桌遊聚會」, found through the public event list. */
export async function openEventId(request: APIRequestContext, origin: string): Promise<string> {
  const res = await request.post('/api/buygo.v1.EventService/ListEvents', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: { page: { limit: 100, offset: 0 } },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const listed = (await res.json()).events as { id: string; settings: { title: string } }[];
  const found = listed.find((e) => e.settings.title === '週末桌遊聚會');
  if (!found) throw new Error('週末桌遊聚會 is not in the event list; did the seed run?');
  return found.id;
}

/** The check-in code of the signed-in member's registration for the event: only its owner is given it. */
export async function myCheckinCode(
  request: APIRequestContext,
  origin: string,
  eventId: string,
): Promise<string> {
  const res = await request.post('/api/buygo.v1.EventService/GetMyEventRegistration', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: { eventId },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const code = ((await res.json()).registration as { checkinCode?: string } | undefined)
    ?.checkinCode;
  if (!code)
    throw new Error('The member has no registration with a check-in code; did the seed run?');
  return code;
}

/** The pickup code of the signed-in member's order in the group buy: only its owner is given it. */
export async function myPickupCode(
  request: APIRequestContext,
  origin: string,
  groupBuyId: string,
): Promise<string> {
  const res = await request.post('/api/buygo.v1.GroupBuyService/GetMyGroupBuyOrder', {
    headers: { Origin: origin, 'Content-Type': 'application/json' },
    data: { groupBuyId },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const code = ((await res.json()).order as { pickupCode?: string } | undefined)?.pickupCode;
  if (!code) throw new Error('The member has no order with a pickup code; did the seed run?');
  return code;
}
