import { Injectable, computed, signal } from '@angular/core';

import { ContactPlatform } from '../api/gen/buygo/v1/common_pb';
import type { PickupType } from '../api/gen/buygo/v1/groupbuy_pb';
import { PICKUP_HOME, PICKUP_STORE, PICKUP_UNSPECIFIED } from './enum-values';
import type { ContactInit, PickupInit } from './groupbuy.service';

/** The pickup as filled on the checkout page; only the fields of `type` count. */
export interface PickupDraft {
  type: PickupType;
  storeBrand: string;
  storeName: string;
  recipientName: string;
  recipientPhone: string;
  address: string;
}

export interface ContactDraft {
  platform: ContactPlatform;
  handle: string;
  note: string;
}

export const EMPTY_PICKUP: PickupDraft = {
  type: PICKUP_UNSPECIFIED,
  storeBrand: '',
  storeName: '',
  recipientName: '',
  recipientPhone: '',
  address: '',
};

export const EMPTY_CONTACT: ContactDraft = {
  platform: ContactPlatform.UNSPECIFIED,
  handle: '',
  note: '',
};

interface DraftState {
  groupBuyId: string;
  noticeAgreed: boolean;
  /** Whether the checkout page has filled it in (its defaults are taken once). */
  filled: boolean;
  pickup: PickupDraft;
  contact: ContactDraft;
}

const EMPTY: DraftState = {
  groupBuyId: '',
  noticeAgreed: false,
  filled: false,
  pickup: EMPTY_PICKUP,
  contact: EMPTY_CONTACT,
};

/**
 * What the member fills in on the notice and checkout pages, kept in
 * memory until the confirm page sends it with SaveMyOrder. One group buy at a
 * time; starting another forgets it, and so do saving and signing out.
 */
@Injectable({ providedIn: 'root' })
export class OrderDraft {
  private readonly state = signal<DraftState>(EMPTY);

  readonly groupBuyId = computed(() => this.state().groupBuyId);
  readonly noticeAgreed = computed(() => this.state().noticeAgreed);
  readonly filled = computed(() => this.state().filled);
  readonly pickup = computed(() => this.state().pickup);
  readonly contact = computed(() => this.state().contact);

  /** Makes the draft belong to `groupBuyId`, empty if it was another one's. */
  use(groupBuyId: string): void {
    if (this.state().groupBuyId !== groupBuyId) this.state.set({ ...EMPTY, groupBuyId });
  }

  setNoticeAgreed(agreed: boolean): void {
    this.state.update((s) => ({ ...s, noticeAgreed: agreed }));
  }

  setDetails(pickup: PickupDraft, contact: ContactDraft): void {
    this.state.update((s) => ({ ...s, filled: true, pickup, contact }));
  }

  clear(): void {
    this.state.set(EMPTY);
  }
}

/** The SaveMyOrder contact: trimmed, the note left out when blank. */
export function contactInit(c: ContactDraft): ContactInit {
  return { platform: c.platform, handle: c.handle.trim(), note: c.note.trim() };
}

/**
 * The SaveMyOrder pickup: only the fields `type` uses (PK-02). A store pickup
 * through the convenience-store system sends none (PK-05).
 */
export function pickupInit(p: PickupDraft, externalStore: boolean): PickupInit {
  const name = p.recipientName.trim();
  const phone = p.recipientPhone.trim();
  switch (p.type) {
    case PICKUP_HOME:
      return {
        type: p.type,
        address: p.address.trim(),
        recipientName: name,
        recipientPhone: phone,
      };
    case PICKUP_STORE:
      return externalStore
        ? { type: p.type }
        : {
            type: p.type,
            storeBrand: p.storeBrand.trim(),
            storeName: p.storeName.trim(),
            recipientName: name,
            recipientPhone: phone,
          };
    default:
      return { type: p.type };
  }
}
