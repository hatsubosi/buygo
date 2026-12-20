import { timestampDate } from '@bufbuild/protobuf/wkt';
import type {
  AttendanceInput,
  Registration,
  RegistrationItem,
} from '../../../core/api/gen/buygo/v1/event_pb';
import { PaymentStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { formatTwd } from '../../../core/groupbuy/money-format';
import type { UiTagTone } from '../../../shared/ui/tag/tag';
import { formatDateTime } from '../../../shared/utils/local-time';
import { PAYMENT_STATUS } from '../../groupbuy/my-order';

/** What SetAttendance takes for one item. */
export type AttendanceEntry = Pick<
  AttendanceInput,
  'eventItemId' | 'attendedQuantity' | 'expectedAttendedQuantity'
>;

/** One item card of a registration's attendance (「出席」). */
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
  /**
   * 「Mia 入場 ×3，已到 1 / 3，點一下加一」: holds the card's visible 「入場 ×3」
   * (WCAG 2.5.3), and says what a press does while it still does something.
   */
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
  const at = item.attendedAt ? formatDateTime(timestampDate(item.attendedAt)) : '';
  return {
    itemId: item.eventItemId,
    title,
    quantity,
    attended,
    full: attended >= quantity,
    single,
    status,
    label: `${name} ${title}，${status}${single || attended >= quantity ? '' : '，點一下加一'}`,
    minusLabel: `${name} ${item.itemName} 已到減一`,
    plusLabel: `${name} ${item.itemName} 已到加一`,
    recorded: by && at ? `${by} · ${at} 登記` : '',
  };
}

/** True when every seat of every item has arrived. */
export function allArrived(r: Registration): boolean {
  return r.items.length > 0 && r.items.every((i) => i.attendedQuantity >= i.quantity);
}

/** 「入場 ×2、午餐便當，都到了」: the items of a registration everyone arrived at, in one line. */
export function arrivedLine(r: Registration): string {
  const names = r.items.map((i) => (i.quantity > 1 ? `${i.itemName} ×${i.quantity}` : i.itemName));
  return `${names.join('、')}，都到了`;
}

/**
 * Pressing the card. One seat: arrived, or not arrived again. Several seats:
 * one more has arrived, and nothing once all have (null): at a door a press
 * too many must not send a whole group back to 0; − takes one off.
 */
export function pressEntry(item: RegistrationItem): AttendanceEntry | null {
  if (item.quantity > 1) return stepEntry(item, 1);
  return {
    eventItemId: item.eventItemId,
    attendedQuantity: item.attendedQuantity >= 1 ? 0 : 1,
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

/** The card's payment line: one tag and a short sentence. */
export interface CardMoney {
  /** 「應補 NT$710」 or 「應退 NT$90」 while the two sides differ; else the payment status. */
  chip: { label: string; tone: UiTagTone };
  /** 「尚未付款，多項目優惠 −NT$120」「部分付款，應付 NT$710，已付 NT$300」「應付 NT$710」 */
  note: string;
}

/**
 * What a registration still owes, in the card's one line. 應付 and 已付 are
 * written out once money has been confirmed (until then 應補 is the 應付).
 */
export function cardMoney(r: Registration): CardMoney {
  const s = r.summary;
  const status =
    PAYMENT_STATUS[s?.status ?? PaymentStatus.UNPAID] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  const paid = s?.confirmedAmount ?? 0n;
  const parts: string[] = [];
  if (diff !== 0n) parts.push(status.label);
  if (diff <= 0n || paid > 0n) parts.push(`應付 ${formatTwd(s?.payable ?? 0n)}`);
  if (diff !== 0n && paid > 0n) parts.push(`已付 ${formatTwd(paid)}`);
  if (r.discount > 0n) parts.push(`多項目優惠 −${formatTwd(r.discount)}`);
  return {
    chip:
      diff > 0n
        ? { label: `應補 ${formatTwd(diff)}`, tone: 'warn' }
        : diff < 0n
          ? { label: `應退 ${formatTwd(-diff)}`, tone: 'warn' }
          : status,
    note: parts.join('，'),
  };
}
