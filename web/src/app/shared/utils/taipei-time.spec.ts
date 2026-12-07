import { formatTaipeiDate, formatTaipeiDateTime, formatTaipeiShortDate } from './taipei-time';

describe('taipei-time', () => {
  // 2026-10-01T17:30:00Z is already 10/02 01:30 in Taipei (UTC+8), whatever the machine's zone.
  const at = new Date('2026-10-01T17:30:00Z');

  it('formats in Asia/Taipei', () => {
    expect(formatTaipeiDate(at)).toBe('2026/10/02');
    expect(formatTaipeiDateTime(at)).toBe('2026/10/02 01:30');
  });

  it('drops the year only when it is the current one', () => {
    expect(formatTaipeiShortDate(at, new Date('2026-12-01T00:00:00Z'))).toBe('10/02');
    expect(formatTaipeiShortDate(at, new Date('2027-01-05T00:00:00Z'))).toBe('2026/10/02');
  });
});
