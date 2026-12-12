import { PaymentStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import type {
  EventItem,
  ItemAttendance,
  ListEventRegistrationsResponse,
  Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import type { RegistrationFilter } from '../../../../core/event/event.service';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import type { UiTagTone } from '../../../../shared/ui/tag/tag';
import { platformLabel } from '../../../groupbuy/checkout';
import { PAYMENT_STATUS } from '../../../groupbuy/my-order';

/** 'all', 'unpaid', 'absent', or 'item:<event item id>'. */
export type ChipKey = string;

export interface Chip {
  key: ChipKey;
  label: string;
  count: number;
}

/** 全部, one per item, 未付清, 還沒到齊 — in that order (canvas EventAttendance). */
export function registrationChips(
  res: ListEventRegistrationsResponse | null,
  items: readonly EventItem[],
): Chip[] {
  const byItem = new Map((res?.attendance ?? []).map((a) => [a.eventItemId, a]));
  return [
    { key: 'all', label: '全部', count: res?.totalCount ?? 0 },
    ...items.map((i) => ({
      key: `item:${i.id}`,
      label: i.name,
      count: byItem.get(i.id)?.registrationCount ?? 0,
    })),
    { key: 'unpaid', label: '未付清', count: res?.notFullyPaidCount ?? 0 },
    { key: 'absent', label: '還沒到齊', count: res?.notFullyAttendedCount ?? 0 },
  ];
}

/** The ListEventRegistrations flags a chip stands for. */
export function chipFilter(key: ChipKey): RegistrationFilter {
  if (key === 'unpaid') return { notFullyPaidOnly: true };
  if (key === 'absent') return { notFullyAttendedOnly: true };
  if (key.startsWith('item:')) return { eventItemId: key.slice(5) };
  return {};
}

export interface ItemTotal {
  id: string;
  name: string;
  attended: number;
  registered: number;
  /** 「上限 24 名額」「不限上限」 */
  cap: string;
  /** 「下限 10 名額，已達到」「下限 8 名額，未達下限（少 2 名額）」「沒有設下限」 */
  min: string;
  /** The phone's shorter lines: 「上限 24」「下限 8 未達」. */
  capShort: string;
  minShort: string;
  short: boolean;
}

/** The head's numbers: every item, or the chosen one only. */
export function itemTotals(
  attendance: readonly ItemAttendance[],
  items: readonly EventItem[],
  chosen: string,
): ItemTotal[] {
  const byItem = new Map(attendance.map((a) => [a.eventItemId, a]));
  return items
    .filter((i) => !chosen || i.id === chosen)
    .map((i) => {
      const a = byItem.get(i.id);
      const registered = a?.registeredQuantity ?? i.registeredQuantity;
      const min = i.minParticipants;
      const short = min !== undefined && registered < min;
      return {
        id: i.id,
        name: i.name,
        attended: a?.attendedQuantity ?? 0,
        registered,
        cap: i.maxParticipants === undefined ? '不限上限' : `上限 ${i.maxParticipants} 名額`,
        min:
          min === undefined
            ? '沒有設下限'
            : short
              ? `下限 ${min} 名額，未達下限（少 ${min - registered} 名額）`
              : `下限 ${min} 名額，已達到`,
        capShort: i.maxParticipants === undefined ? '不限上限' : `上限 ${i.maxParticipants}`,
        minShort:
          min === undefined ? '沒有下限' : short ? `下限 ${min} 未達` : `下限 ${min} 已達到`,
        short,
      };
    });
}

export interface RegistrationRow {
  registration: Registration;
  name: string;
  /** 「LINE · hua_tw」 */
  contact: string;
  payable: string;
  /** 「−NT$50」 or 「—」 */
  discount: string;
  payment: { label: string; tone: UiTagTone; detail: string };
  /** Seats have arrived: 移除報名 is refused (RG-10). */
  attended: boolean;
}

export function registrationRow(r: Registration): RegistrationRow {
  const s = r.summary;
  const status = s?.status ?? PaymentStatus.UNPAID;
  const view = PAYMENT_STATUS[status] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  const owed =
    diff > 0n ? ` · 應補 ${formatTwd(diff)}` : diff < 0n ? ` · 應退 ${formatTwd(-diff)}` : '';
  const c = r.contact;
  return {
    registration: r,
    name: r.user?.displayName ?? '',
    contact: c && c.handle ? `${platformLabel(c.platform)} · ${c.handle}` : '',
    payable: formatTwd(s?.payable ?? 0n),
    discount: r.discount > 0n ? `−${formatTwd(r.discount)}` : '—',
    payment: {
      label: view.label,
      tone: view.tone,
      detail: `已付 ${formatTwd(s?.confirmedAmount ?? 0n)}${owed}`,
    },
    attended: r.items.some((i) => i.attendedQuantity > 0),
  };
}
