import type {
  EventItem,
  ItemAttendance,
  ListEventRegistrationsResponse,
  Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import type { RegistrationFilter } from '../../../../core/event/event.service';
import { registrantName } from '../../../../core/event/registrant-name';
import { platformLabel } from '../../../groupbuy/checkout';

/** 'all', 'unpaid', 'absent', or 'item:<event item id>'. */
export type ChipKey = string;

export interface Chip {
  key: ChipKey;
  label: string;
  count: number;
}

/** 全部, 還沒到齊, 未付清, then one per item — in that order. */
export function registrationChips(
  res: ListEventRegistrationsResponse | null,
  items: readonly EventItem[],
): Chip[] {
  const byItem = new Map((res?.attendance ?? []).map((a) => [a.eventItemId, a]));
  return [
    { key: 'all', label: '全部', count: res?.totalCount ?? 0 },
    { key: 'absent', label: '還沒到齊', count: res?.notFullyAttendedCount ?? 0 },
    { key: 'unpaid', label: '未付清', count: res?.notFullyPaidCount ?? 0 },
    ...items.map((i) => ({
      key: `item:${i.id}`,
      label: i.name,
      count: byItem.get(i.id)?.registrationCount ?? 0,
    })),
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
  /** 「上限 24 名額」「上限 2 名額，已額滿」「不限上限」 */
  cap: string;
  /** 「下限 10 名額，已達到」「下限 8 名額，未達下限（少 2 名額）」; '' when no minimum is set. */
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
      const max = i.maxParticipants;
      const full = max !== undefined && registered >= max ? '，已額滿' : '';
      return {
        id: i.id,
        name: i.name,
        attended: a?.attendedQuantity ?? 0,
        registered,
        cap: max === undefined ? '不限上限' : `上限 ${max} 名額${full}`,
        min:
          min === undefined
            ? ''
            : short
              ? `下限 ${min} 名額，未達下限（少 ${min - registered} 名額）`
              : `下限 ${min} 名額，已達到`,
        capShort: max === undefined ? '不限上限' : `上限 ${max}${full}`,
        minShort: min === undefined ? '' : short ? `下限 ${min} 未達` : `下限 ${min} 已達到`,
        short,
      };
    });
}

export interface RegistrationRow {
  registration: Registration;
  name: string;
  /** 「LINE · hua_tw」 */
  contact: string;
}

export function registrationRow(r: Registration): RegistrationRow {
  const c = r.contact;
  return {
    registration: r,
    name: registrantName(r),
    contact: c && c.handle ? `${platformLabel(c.platform)} · ${c.handle}` : '',
  };
}

/** Seats have arrived: 移除報名 is refused (RG-10). */
export function hasArrived(r: Registration): boolean {
  return r.items.some((i) => i.attendedQuantity > 0);
}

/** More items than this and the list no longer gives each one a column. */
export const MAX_COLUMNS = 6;

/**
 * The list's columns from 900px, one per item and a wider one where several
 * seats can be taken (its cell also holds − and +); null when the items are
 * too many to line up, and their names go back into the cells.
 */
export function itemColumns(items: readonly EventItem[]): string | null {
  if (items.length === 0 || items.length > MAX_COLUMNS) return null;
  return items.map((i) => (i.allowMultiple ? 'minmax(0, 2fr)' : 'minmax(0, 1fr)')).join(' ');
}
