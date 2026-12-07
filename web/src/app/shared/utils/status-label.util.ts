import { OrderItemStatus, LegacyPaymentStatus } from '../../core/api/gen/buygo/v1/groupbuy_pb';

export function getPaymentStatusLabel(status: number): string {
  switch (status) {
    case LegacyPaymentStatus.CONFIRMED:
      return 'Paid';
    case LegacyPaymentStatus.SUBMITTED:
      return 'Submitted';
    case LegacyPaymentStatus.UNSET:
      return 'Unpaid';
    case LegacyPaymentStatus.REJECTED:
      return 'Rejected';
    default:
      return 'Unknown';
  }
}

export function getOrderItemStatusLabel(status: number): string {
  switch (status) {
    case OrderItemStatus.UNORDERED:
      return 'Unordered';
    case OrderItemStatus.ORDERED:
      return 'Ordered';
    case OrderItemStatus.ARRIVED_OVERSEAS:
      return 'Overseas';
    case OrderItemStatus.ARRIVED_DOMESTIC:
      return 'Arrived';
    case OrderItemStatus.READY_FOR_PICKUP:
      return 'Ready';
    case OrderItemStatus.SENT:
      return 'Sent/Picked Up';
    case OrderItemStatus.FAILED:
      return 'Cancelled';
    default:
      return 'Pending';
  }
}

export function getShippingStatusLabelFromItems(items: { status: number }[] | undefined): string {
  if (!items || items.length === 0) return 'Empty';
  if (items.every((item) => item.status === 6)) return 'Shipped';
  if (items.some((item) => item.status === 5)) return 'Ready to Ship';
  if (items.some((item) => item.status === 4)) return 'Arrived Domestic';
  if (items.some((item) => item.status === 3)) return 'Arrived Overseas';
  if (items.some((item) => item.status === 2)) return 'Ordered';
  if (items.some((item) => item.status === 1)) return 'Unordered';
  return 'Processing';
}
