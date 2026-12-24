import type { BundleOpening, OrderItemStatus, PickupType } from '../api/gen/buygo/v1/groupbuy_pb';

/**
 * The numbers of the contract's enum values that code loaded at start-up
 * compares against. The cart and the order draft are created with the app,
 * and importing the enums themselves from `groupbuy_pb` would put that file's
 * whole descriptor (about 29 kB) into the first load; a type-only import
 * does not. Each constant has its member's type, so the compiler refuses a
 * number that is not that member's value, and `enum-values.spec.ts` compares
 * each one with the generated enum.
 */
export const ITEM_UNORDERED: OrderItemStatus.UNORDERED = 1;
export const ITEM_FAILED: OrderItemStatus.FAILED = 7;

export const PICKUP_UNSPECIFIED: PickupType.UNSPECIFIED = 0;
export const PICKUP_HOME: PickupType.HOME = 2;
export const PICKUP_STORE: PickupType.STORE = 3;

export const BUNDLE_MEMBERS: BundleOpening.MEMBERS = 2;
