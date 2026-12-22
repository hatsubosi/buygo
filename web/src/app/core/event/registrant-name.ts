import type { UserRef } from '../api/gen/buygo/v1/common_pb';

/** A walk-in whose typed name has been cleared (EV-04). */
export const WALK_IN_LABEL = '現場報名';

/** What of a registration says who it is; an order has no walk-in fields. */
export interface Registrant {
  user?: UserRef;
  walkIn?: boolean;
  walkInName?: string;
}

/**
 * Who a registration is for: the member's display name, or a walk-in's typed
 * name (RG-21), 「現場報名」 once that has been cleared.
 */
export function registrantName(r: Registrant): string {
  if (r.walkIn) return r.walkInName || WALK_IN_LABEL;
  return r.user?.displayName ?? '';
}
