import { timestampDate } from '@bufbuild/protobuf/wkt';
import type {
  AttendanceInput,
  Registration,
  RegistrationItem,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { formatTaipeiDateTime } from '../../../shared/utils/taipei-time';

/** What SetAttendance takes for one item. */
export type AttendanceEntry = Pick<
  AttendanceInput,
  'eventItemId' | 'attendedQuantity' | 'expectedAttendedQuantity'
>;

/** One item card of a registration's attendance (5-9「出席」). */
export interface AttendanceCard {
  itemId: string;
  /** 「入場 ×3」 */
  title: string;
  quantity: number;
  attended: number;
  /** Every seat arrived: the card is pressed. */
  full: boolean;
  /** One seat: the box is a tick; several: the box shows the number and +/- appear. */
  single: boolean;
  /** 「未到」「已到」「已到 1 / 3」「已到齊」 */
  status: string;
  /** 「Mia 入場 ×3，已到 1 / 3」: holds the card's visible 「入場 ×3」 (WCAG 2.5.3). */
  label: string;
  minusLabel: string;
  plusLabel: string;
  /** 「小安 · 2026/12/20 13:05 登記」, or '' when nothing was recorded or the recorder is not given. */
  recorded: string;
}

/** The words for an item's arrived seats (GLOSSARY: 未到／已到、已到 n / m、已到齊). */
export function attendanceStatus(attended: number, quantity: number): string {
  if (quantity <= 1) return attended >= 1 ? '已到' : '未到';
  if (attended >= quantity) return '已到齊';
  return `已到 ${attended} / ${quantity}`;
}

export function attendanceCard(
  name: string,
  item: RegistrationItem,
  attended = item.attendedQuantity,
): AttendanceCard {
  const quantity = item.quantity;
  const single = quantity <= 1;
  const status = attendanceStatus(attended, quantity);
  const title = `${item.itemName} ×${quantity}`;
  const by = item.attendedBy?.displayName;
  const at = item.attendedAt ? formatTaipeiDateTime(timestampDate(item.attendedAt)) : '';
  return {
    itemId: item.eventItemId,
    title,
    quantity,
    attended,
    full: attended >= quantity,
    single,
    status,
    label: `${name} ${title}，${status}`,
    minusLabel: `${name} ${item.itemName} 已到減一`,
    plusLabel: `${name} ${item.itemName} 已到加一`,
    recorded: by && at ? `${by} · ${at} 登記` : '',
  };
}

/** True when every seat of every item has arrived. */
export function allArrived(r: Registration): boolean {
  return r.items.length > 0 && r.items.every((i) => i.attendedQuantity >= i.quantity);
}

/** Pressing the card: all seats arrived, or back to 0 when they already had. */
export function toggleEntry(item: RegistrationItem): AttendanceEntry {
  return {
    eventItemId: item.eventItemId,
    attendedQuantity: item.attendedQuantity >= item.quantity ? 0 : item.quantity,
    expectedAttendedQuantity: item.attendedQuantity,
  };
}

/** +1 or −1, kept within 0 and the seats registered; null when it would not move. */
export function stepEntry(item: RegistrationItem, by: 1 | -1): AttendanceEntry | null {
  const next = Math.min(item.quantity, Math.max(0, item.attendedQuantity + by));
  if (next === item.attendedQuantity) return null;
  return {
    eventItemId: item.eventItemId,
    attendedQuantity: next,
    expectedAttendedQuantity: item.attendedQuantity,
  };
}

/** 全部到齊: every item not yet full set to its seats. */
export function allEntries(r: Registration): AttendanceEntry[] {
  return r.items
    .filter((i) => i.attendedQuantity < i.quantity)
    .map((i) => ({
      eventItemId: i.eventItemId,
      attendedQuantity: i.quantity,
      expectedAttendedQuantity: i.attendedQuantity,
    }));
}

/** The registration as it will look once the entries are written (shown while the call runs). */
export function withEntries(r: Registration, entries: readonly AttendanceEntry[]): Registration {
  const by = new Map(entries.map((e) => [e.eventItemId, e.attendedQuantity]));
  return {
    ...r,
    items: r.items.map((i) =>
      by.has(i.eventItemId) ? { ...i, attendedQuantity: by.get(i.eventItemId) ?? 0 } : i,
    ),
  };
}
