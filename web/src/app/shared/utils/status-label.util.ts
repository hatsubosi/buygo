import { LegacyPaymentStatus } from '../../core/api/gen/buygo/v1/groupbuy_pb';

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
