import { describe, expect, it } from 'vitest';

import { OrderItemStatus, LegacyPaymentStatus } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  getOrderItemStatusLabel,
  getPaymentStatusLabel,
  getShippingStatusLabelFromItems,
} from './status-label.util';

describe('status-label util', () => {
  it('maps payment status to labels', () => {
    expect(getPaymentStatusLabel(LegacyPaymentStatus.CONFIRMED)).toBe('Paid');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.SUBMITTED)).toBe('Submitted');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.UNSET)).toBe('Unpaid');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.REJECTED)).toBe('Rejected');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.UNSPECIFIED)).toBe('Unknown');
  });

  it('maps order item status to labels', () => {
    expect(getOrderItemStatusLabel(OrderItemStatus.UNORDERED)).toBe('Unordered');
    expect(getOrderItemStatusLabel(OrderItemStatus.ORDERED)).toBe('Ordered');
    expect(getOrderItemStatusLabel(OrderItemStatus.ARRIVED_OVERSEAS)).toBe('Overseas');
    expect(getOrderItemStatusLabel(OrderItemStatus.ARRIVED_DOMESTIC)).toBe('Arrived');
    expect(getOrderItemStatusLabel(OrderItemStatus.READY_FOR_PICKUP)).toBe('Ready');
    expect(getOrderItemStatusLabel(OrderItemStatus.SENT)).toBe('Sent/Picked Up');
    expect(getOrderItemStatusLabel(OrderItemStatus.FAILED)).toBe('Cancelled');
    expect(getOrderItemStatusLabel(OrderItemStatus.UNSPECIFIED)).toBe('Pending');
  });

  it('maps shipping status by priority from order items', () => {
    expect(getShippingStatusLabelFromItems(undefined)).toBe('Empty');
    expect(getShippingStatusLabelFromItems([])).toBe('Empty');
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.SENT }])).toBe('Shipped');
    expect(
      getShippingStatusLabelFromItems([
        { status: OrderItemStatus.SENT },
        { status: OrderItemStatus.READY_FOR_PICKUP },
      ]),
    ).toBe('Ready to Ship');
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.ARRIVED_DOMESTIC }])).toBe(
      'Arrived Domestic',
    );
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.ARRIVED_OVERSEAS }])).toBe(
      'Arrived Overseas',
    );
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.ORDERED }])).toBe('Ordered');
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.UNORDERED }])).toBe(
      'Unordered',
    );
    expect(getShippingStatusLabelFromItems([{ status: OrderItemStatus.UNSPECIFIED }])).toBe(
      'Processing',
    );
  });
});
