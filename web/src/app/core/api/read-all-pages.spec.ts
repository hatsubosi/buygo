import { describe, expect, it } from 'vitest';

import { ALL_PAGES_SIZE, readAllPages } from './read-all-pages';

/** A server holding `n` rows that honours limit and offset, capped at 200. */
function server(n: number, opts: { total?: boolean } = {}) {
  const requests: { limit: number; offset: number }[] = [];
  const read = (page: { limit: number; offset: number }) => {
    requests.push(page);
    const rows = Array.from({ length: n }, (_, i) => i).slice(
      page.offset,
      page.offset + Math.min(page.limit, 200),
    );
    return Promise.resolve({ rows, total: opts.total === false ? undefined : n });
  };
  return { read, requests };
}

describe('readAllPages', () => {
  it('reads 200 rows at a time until every row is in hand', async () => {
    const s = server(450);
    const all = await readAllPages(s.read);
    expect(all).toHaveLength(450);
    expect(all).toEqual(Array.from({ length: 450 }, (_, i) => i));
    expect(s.requests).toEqual([
      { limit: ALL_PAGES_SIZE, offset: 0 },
      { limit: ALL_PAGES_SIZE, offset: 200 },
      { limit: ALL_PAGES_SIZE, offset: 400 },
    ]);
  });

  it('asks once when one page holds everything, also at exactly 200 rows', async () => {
    for (const n of [0, 60, 200]) {
      const s = server(n);
      expect(await readAllPages(s.read)).toHaveLength(n);
      expect(s.requests).toHaveLength(1);
    }
  });

  it('stops at an empty page even when the total is larger than the rows served', async () => {
    let calls = 0;
    const all = await readAllPages(() => {
      calls++;
      return Promise.resolve({ rows: calls === 1 ? [1, 2] : [], total: 99 });
    });
    expect(all).toEqual([1, 2]);
    expect(calls).toBe(2);
  });

  it('takes an answer without a total as the whole list', async () => {
    const s = server(300, { total: false });
    expect(await readAllPages(s.read)).toHaveLength(200);
    expect(s.requests).toHaveLength(1);
  });

  it('passes a failure on', async () => {
    await expect(readAllPages(() => Promise.reject(new Error('boom')))).rejects.toThrow('boom');
  });
});
