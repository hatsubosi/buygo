import {
  ContactPlatform,
  PaymentMethod,
  type Contact,
  type Payment,
} from '../../core/api/gen/buygo/v1/common_pb';
import type { Me } from '../../core/api/gen/buygo/v1/user_pb';
import {
  PaymentTiming,
  PickupInfoMode,
  PickupTiming,
  PickupType,
  type GroupBuy,
  type Order,
  type Pickup,
  type PickupOption,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import {
  EMPTY_CONTACT,
  EMPTY_PICKUP,
  type ContactDraft,
  type PickupDraft,
} from '../../core/groupbuy/order-draft';

/** Text limits in characters (OR-18). */
export const MAX_NOTE = 500;
export const MAX_ADDRESS = 200;
export const MAX_SHORT = 50;
export const MAX_HANDLE = 100;

export const PICKUP_LABELS: Record<number, string> = {
  [PickupType.SELF]: '自取',
  [PickupType.STORE]: '店到店',
  [PickupType.HOME]: '宅配',
};

export const STORE_BRANDS = ['7-ELEVEN', '全家', '萊爾富', 'OK'];

export const CONTACT_PLATFORMS: { value: ContactPlatform; label: string }[] = [
  { value: ContactPlatform.LINE, label: 'LINE' },
  { value: ContactPlatform.DISCORD, label: 'Discord' },
  { value: ContactPlatform.PLURK, label: 'Plurk' },
  { value: ContactPlatform.OTHER, label: '其他' },
];

export function platformLabel(p: ContactPlatform): string {
  return CONTACT_PLATFORMS.find((x) => x.value === p)?.label ?? '';
}

/** 免運 or +NT$60 */
export function feeLabel(fee: bigint): string {
  return fee > 0n ? `+${formatTwd(fee)}` : '免運';
}

/** Whether this group buy asks for the pickup when ordering (PK-03, PK-04). */
export function pickupAtOrder(gb: GroupBuy): boolean {
  return gb.settings?.pickupTiming !== PickupTiming.AT_ARRIVAL;
}

/** The offered option of `type`, if any. */
export function optionOf(gb: GroupBuy, type: PickupType): PickupOption | undefined {
  return gb.settings?.pickupOptions.find((o) => o.type === type);
}

/** A store pickup filled in the convenience-store system, not here (PK-05). */
export function isExternalStore(option: PickupOption | undefined): boolean {
  return option?.type === PickupType.STORE && option.infoMode === PickupInfoMode.EXTERNAL_LINK;
}

/** The notice page shows while the group buy has a notice this order has not agreed to. */
export function needsNotice(gb: GroupBuy, order: Order | undefined): boolean {
  return !!gb.settings?.noticeText.trim() && !order?.noticeAgreedAt;
}

/**
 * The recipient's data was cleared, 90 days after the group buy was archived
 * (GB-22): neither pickup can be saved without a recipient (PK-02). A store
 * chosen in the convenience-store system has no store name here either.
 */
export function recipientCleared(p: Pickup | undefined): boolean {
  if (!p || p.recipientName) return false;
  return p.type === PickupType.HOME ? !p.address : p.type === PickupType.STORE && !!p.storeName;
}

/** What stands where the recipient was. */
export const RECIPIENT_CLEARED = '收件資料已清掉（封存滿 90 天）';

/** 40217, 已清掉 on a transfer whose digits were cleared (GB-22, EV-04), or empty for cash. */
export function accountDigits(p: Payment): string {
  return p.method === PaymentMethod.TRANSFER ? p.accountLast5 || '已清掉' : '';
}

/** The newest of the member's other orders that has a contact. */
function latest(orders: readonly Order[], groupBuyId: string, has: (o: Order) => boolean) {
  let best: Order | undefined;
  for (const o of orders) {
    if (o.groupBuyId === groupBuyId || !has(o)) continue;
    const at = o.createdAt?.seconds ?? 0n;
    if (!best || at > (best.createdAt?.seconds ?? 0n)) best = o;
  }
  return best;
}

function fromContact(c: Contact | undefined, withNote: boolean): ContactDraft | undefined {
  if (!c || c.platform === ContactPlatform.UNSPECIFIED || !c.handle) return undefined;
  return { platform: c.platform, handle: c.handle, note: withNote ? c.note : '' };
}

/**
 * The contact to start from: this order's, else the profile's default, else
 * the one on the member's latest other order. The note is per order, so it
 * only comes from this one.
 */
export function defaultContact(
  order: Order | undefined,
  me: Me | null,
  orders: readonly Order[],
  groupBuyId: string,
): ContactDraft {
  return (
    fromContact(order?.contact, true) ??
    fromContact(me?.defaultContact, false) ??
    fromContact(
      latest(orders, groupBuyId, (o) => !!fromContact(o.contact, false))?.contact,
      false,
    ) ??
    EMPTY_CONTACT
  );
}

function fromPickup(p: Pickup | undefined): PickupDraft | undefined {
  if (!p || p.type === PickupType.UNSPECIFIED) return undefined;
  return {
    type: p.type,
    storeBrand: p.storeBrand,
    storeName: p.storeName,
    recipientName: p.recipientName,
    recipientPhone: p.recipientPhone,
    address: p.address,
  };
}

/**
 * The pickup to start from: this order's, else the latest other order's when
 * this group buy offers that type and its recipient was not cleared, else the
 * only option when there is one.
 */
export function defaultPickup(
  gb: GroupBuy,
  order: Order | undefined,
  orders: readonly Order[],
): PickupDraft {
  const own = fromPickup(order?.pickup);
  if (own && optionOf(gb, own.type)) return own;
  const offered = (o: Order) =>
    !!o.pickup && !!optionOf(gb, o.pickup.type) && !recipientCleared(o.pickup);
  const past = fromPickup(latest(orders, gb.id, offered)?.pickup);
  if (past) return past;
  const options = gb.settings?.pickupOptions ?? [];
  return options.length === 1 ? { ...EMPTY_PICKUP, type: options[0].type } : EMPTY_PICKUP;
}

export type PickupField =
  'type' | 'storeBrand' | 'storeName' | 'recipientName' | 'recipientPhone' | 'address';

/** What is wrong with each pickup field (PK-02, PK-05, OR-18); empty when it is fine. */
export function pickupErrors(gb: GroupBuy, p: PickupDraft): Partial<Record<PickupField, string>> {
  const out: Partial<Record<PickupField, string>> = {};
  const option = optionOf(gb, p.type);
  if (!option) {
    out.type = '請選擇取貨方式';
    return out;
  }
  const need = (field: PickupField, value: string, label: string, max: number) => {
    const v = value.trim();
    if (!v) out[field] = `請填寫${label}`;
    else if ([...v].length > max) out[field] = `${label}最多 ${max} 個字`;
  };
  if (p.type === PickupType.HOME) {
    need('address', p.address, '地址', MAX_ADDRESS);
    need('recipientName', p.recipientName, '收件人姓名', MAX_SHORT);
    need('recipientPhone', p.recipientPhone, '手機', MAX_SHORT);
  } else if (p.type === PickupType.STORE && !isExternalStore(option)) {
    need('storeBrand', p.storeBrand, '超商', MAX_SHORT);
    need('storeName', p.storeName, '門市名稱', MAX_SHORT);
    need('recipientName', p.recipientName, '收件人姓名', MAX_SHORT);
    need('recipientPhone', p.recipientPhone, '手機', MAX_SHORT);
  }
  return out;
}

export type ContactField = 'platform' | 'handle' | 'note';

/** What is wrong with each contact field (OR-11, OR-18). */
export function contactErrors(c: ContactDraft): Partial<Record<ContactField, string>> {
  const out: Partial<Record<ContactField, string>> = {};
  if (c.platform === ContactPlatform.UNSPECIFIED) out.platform = '請選擇聯絡方式';
  const handle = c.handle.trim();
  if (!handle) out.handle = '請填寫 ID';
  else if ([...handle].length > MAX_HANDLE) out.handle = `ID 最多 ${MAX_HANDLE} 個字`;
  if ([...c.note.trim()].length > MAX_NOTE) out.note = `備註最多 ${MAX_NOTE} 個字`;
  return out;
}

/**
 * The shipping fee the order would get: the one already on it when the type
 * stays the same (A-3b keeps it), else the option's current fee; 0 while the
 * pickup is chosen after arrival. An estimate until the server answers.
 */
export function shippingEstimate(gb: GroupBuy, order: Order | undefined, p: PickupDraft): bigint {
  if (!pickupAtOrder(gb)) return 0n;
  if (order?.pickup && order.pickup.type === p.type) return order.shippingFee;
  return optionOf(gb, p.type)?.fee ?? 0n;
}

/** 店到店 · 7-ELEVEN 松江門市 / 宅配 · 地址 / 自取 */
export function pickupLine(gb: GroupBuy, p: PickupDraft): string {
  const label = PICKUP_LABELS[p.type] ?? '';
  if (p.type === PickupType.STORE) {
    return isExternalStore(optionOf(gb, p.type))
      ? `${label} · 下單後到超商系統填寫`
      : `${label} · ${p.storeBrand.trim()} ${p.storeName.trim()}`;
  }
  if (p.type === PickupType.HOME) return `${label} · ${p.address.trim()}`;
  return label;
}

/** 王小明 · 0912-345-678, or empty when the pickup takes no recipient here. */
export function recipientLine(gb: GroupBuy, p: PickupDraft): string {
  const takes =
    p.type === PickupType.HOME ||
    (p.type === PickupType.STORE && !isExternalStore(optionOf(gb, p.type)));
  return takes ? `${p.recipientName.trim()} · ${p.recipientPhone.trim()}` : '';
}

/**
 * What the member is told about paying, by the group buy's payment timing.
 * Changing an order names no amount: part of it may be paid or reported.
 */
export function paymentTimingNote(
  timing: PaymentTiming | undefined,
  total: bigint,
  changing: boolean,
): string {
  if (timing === PaymentTiming.AT_DELIVERY) {
    return '出貨時才收款：送出後先不用付，出貨前訂單頁會顯示應付多少。';
  }
  if (changing) return '送出後，訂單頁會顯示還要付多少。';
  return `送出後請付款 ${formatTwd(total)} 並回報，主辦人收到款才會向官方下單。`;
}
