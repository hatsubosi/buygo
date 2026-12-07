import { describe, expect, it } from 'vitest';

import { LegacyPaymentStatus } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { getPaymentStatusLabel } from './status-label.util';

describe('status-label util', () => {
  it('maps payment status to labels', () => {
    expect(getPaymentStatusLabel(LegacyPaymentStatus.CONFIRMED)).toBe('Paid');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.SUBMITTED)).toBe('Submitted');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.UNSET)).toBe('Unpaid');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.REJECTED)).toBe('Rejected');
    expect(getPaymentStatusLabel(LegacyPaymentStatus.UNSPECIFIED)).toBe('Unknown');
  });
});
