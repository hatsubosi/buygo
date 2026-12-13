/** Rows asked for per request when a list is read to the end (the server's cap, PG-01). */
export const ALL_PAGES_SIZE = 200;

/** One page of a list: its rows and, when the server said, how many rows there are in all. */
export interface ListPage<T> {
  rows: T[];
  total?: number;
}

/**
 * Reads a paged list to the end: 200 rows at a time, until `total` rows are
 * in hand or a page comes back empty. A response with no total is taken to be
 * the whole list. For the screens that show or pick from the full list.
 */
export async function readAllPages<T>(
  read: (page: { limit: number; offset: number }) => Promise<ListPage<T>>,
): Promise<T[]> {
  const all: T[] = [];
  for (;;) {
    const page = await read({ limit: ALL_PAGES_SIZE, offset: all.length });
    all.push(...page.rows);
    if (page.rows.length === 0 || page.total === undefined || all.length >= page.total) {
      return all;
    }
  }
}
