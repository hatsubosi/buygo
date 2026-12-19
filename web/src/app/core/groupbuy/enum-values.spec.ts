import { OrderItemStatus, PickupType } from '../api/gen/buygo/v1/groupbuy_pb';
import {
  ITEM_FAILED,
  ITEM_UNORDERED,
  PICKUP_HOME,
  PICKUP_STORE,
  PICKUP_UNSPECIFIED,
} from './enum-values';

describe('enum values kept apart from the generated code', () => {
  it('are the numbers of the generated enums', () => {
    expect(ITEM_UNORDERED).toBe(OrderItemStatus.UNORDERED);
    expect(ITEM_FAILED).toBe(OrderItemStatus.FAILED);
    expect(PICKUP_UNSPECIFIED).toBe(PickupType.UNSPECIFIED);
    expect(PICKUP_HOME).toBe(PickupType.HOME);
    expect(PICKUP_STORE).toBe(PickupType.STORE);
  });
});
