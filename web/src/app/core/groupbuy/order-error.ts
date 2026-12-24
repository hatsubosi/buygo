import { Code, ConnectError } from '@connectrpc/connect';

import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { serverText } from '../../shared/utils/rpc-error';

/** The machine-readable part of an order error (A-17 ErrorDetail). */
export interface OrderErrorDetail {
  /** A-17 reason, e.g. QUANTITY_EXCEEDED; empty when the error has none. */
  reason: string;
  specId: string;
  /** What is still available, for QUANTITY_EXCEEDED. */
  remaining: number;
  /** Set when the error is about one opened bundle. */
  bundleId?: string;
}

/** The ErrorDetail an RPC error carries, or undefined when it has none. */
export function orderErrorDetail(err: unknown): OrderErrorDetail | undefined {
  if (!(err instanceof ConnectError)) return undefined;
  const d = err.findDetails(ErrorDetailSchema)[0];
  if (!d) return undefined;
  const out = { reason: d.reason, specId: d.specId, remaining: d.remaining };
  return d.bundleId ? { ...out, bundleId: d.bundleId } : out;
}

/**
 * The message to show next to the failed action (frontend.md 錯誤). A
 * quantity error says how many are left (QUANTITY_EXCEEDED); every other
 * error shows the server's message, which is written for users.
 */
export function orderErrorMessage(err: unknown): string {
  const d = orderErrorDetail(err);
  if (d?.reason === 'QUANTITY_EXCEEDED') {
    return d.remaining > 0 ? `數量不足，還剩 ${d.remaining} 個` : '數量不足，已經沒有了';
  }
  if (err instanceof ConnectError) return serverText(err);
  return '發生錯誤，請稍後再試';
}

/** Codes that do not say whether a write was made: it may have been. */
const OUTCOME_UNKNOWN: readonly Code[] = [
  Code.Unknown,
  Code.Canceled,
  Code.DeadlineExceeded,
  Code.Internal,
  Code.Unavailable,
  Code.DataLoss,
];

/** Whether a failed write may have been made: a lost answer, a timeout, a broken server. */
export function outcomeUnknown(err: unknown): boolean {
  return !isRefusal(err);
}

/** Whether the server itself turned the request down, so that nothing was written. */
function isRefusal(err: unknown): boolean {
  return err instanceof ConnectError && !OUTCOME_UNKNOWN.includes(err.code);
}

/**
 * The order is not as this request thought (CONFLICT). For an opening: this
 * request wrote nothing, but its ID may be a bundle the member has already.
 */
export function isConflict(err: unknown): boolean {
  return orderErrorDetail(err)?.reason === 'CONFLICT';
}

/**
 * Whether a failed save with an opening settles what became of it: the server
 * refused it for a reason other than the bundle being there already.
 */
export function refusesOpening(err: unknown): boolean {
  return isRefusal(err) && !isConflict(err);
}

/** What the screen knows of the bundle an action was about, to name it. */
export interface BundleNames {
  /** The piece's name, e.g. A 款. */
  piece: (specId: string) => string;
  /** 第 N 套 of the bundle. */
  number: (bundleId: string) => number | undefined;
  /** How many bundles the product may have. */
  max: number | undefined;
}

/**
 * The sentence for a refused open, claim, unclaim or cancel of a bundle. The
 * screen reads the bundle again after any of them, so what it shows beside
 * the sentence is what the server has now.
 */
export function bundleErrorMessage(err: unknown, names: BundleNames): string {
  const d = orderErrorDetail(err);
  switch (d?.reason) {
    case 'QUANTITY_EXCEEDED': {
      // Without a bundle it is not a claim somebody else got first.
      if (!d.bundleId) break;
      return `${names.piece(d.specId) || '這個子項目'}剛剛被認領了。`;
    }
    case 'BUNDLE_SETTLED': {
      const n = names.number(d.bundleId ?? '');
      return `${n === undefined ? '這一套' : `第 ${n} 套`}已經結算，不能再改。`;
    }
    case 'BUNDLE_LIMIT':
      return names.max === undefined ? orderErrorMessage(err) : `已經開滿 ${names.max} 套了。`;
    case 'CONFLICT':
      return '剛剛有人改過，請再看一次。';
  }
  // BUNDLE_OWNER, NOT_OPEN and the rest: the server writes them for the member.
  return orderErrorMessage(err);
}
