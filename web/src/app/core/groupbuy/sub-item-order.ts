import type { Product } from '../api/gen/buygo/v1/groupbuy_pb';

/**
 * The lines of each bundle in the order the product lists its sub-items,
 * together where the bundle's first line stood. Lines of one sub-item keep the
 * order they had among themselves, and other lines keep theirs.
 */
export function inSubItemOrder<T extends { specId: string; bundleId?: string }>(
  lines: readonly T[],
  products: readonly Product[],
): T[] {
  const at = new Map(products.flatMap((p) => p.specs.map((s, i) => [s.id, i] as const)));
  const place = (line: T) => at.get(line.specId) ?? Number.MAX_SAFE_INTEGER;
  const bundles = new Set<string>();
  return lines.flatMap((line) => {
    const { bundleId } = line;
    if (!bundleId) return [line];
    if (bundles.has(bundleId)) return [];
    bundles.add(bundleId);
    return lines.filter((l) => l.bundleId === bundleId).sort((a, b) => place(a) - place(b));
  });
}
