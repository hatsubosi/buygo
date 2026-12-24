import { Injectable, inject, signal } from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';

import type { GroupBuy, Order, Product } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { loadErrorReason } from '../../shared/utils/rpc-error';
import { isOpen } from './shop';

/**
 * What the group-buy page and the product detail page read (GetGroupBuy and,
 * for a signed-in member, GetMyGroupBuyOrder), kept so that moving between
 * the two does not show a skeleton again. The selection itself lives in
 * GroupBuyCart: it starts from the order on the first read of a group buy,
 * and later reads refresh the products and the order under it, keeping what
 * the member changed and has not saved while they still can.
 */
@Injectable({ providedIn: 'root' })
export class GroupBuyShop {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly auth = inject(AuthService);
  private readonly cart = inject(GroupBuyCart);

  /** The group buy and the user the content on screen was read for. */
  private readonly _loadedFor = signal('');
  private readonly _groupBuy = signal<GroupBuy | null>(null);
  private readonly _products = signal<readonly Product[]>([]);
  private readonly _proposedProducts = signal<readonly Product[]>([]);
  private readonly _order = signal<Order | undefined>(undefined);
  private readonly _loading = signal(false);
  private readonly _notFound = signal(false);
  private readonly _loadFailed = signal<{ reason: string } | null>(null);

  readonly groupBuy = this._groupBuy.asReadonly();
  readonly products = this._products.asReadonly();
  /** The proposed products the server lets this viewer read (PX-18). */
  readonly proposedProducts = this._proposedProducts.asReadonly();
  /** The member's order here; undefined for a guest or without one. */
  readonly order = this._order.asReadonly();
  /** True only while nothing of this group buy is on screen yet. */
  readonly loading = this._loading.asReadonly();
  readonly notFound = this._notFound.asReadonly();
  readonly loadFailed = this._loadFailed.asReadonly();

  private generation = 0;

  /** Puts the order an RPC answered with (or none, once cancelled) on screen. */
  setOrder(order: Order | undefined): void {
    this._order.set(order);
  }

  /**
   * Reads group buy `id`. A group buy already shown keeps its content while
   * the new read runs; a failure then leaves it as it was. Whether this read
   * is what the store now shows.
   */
  async load(id: string): Promise<boolean> {
    const generation = ++this.generation;
    await this.auth.whenReady();
    if (generation !== this.generation) return false;
    // Another user (signed out, or in as someone else) gets a fresh start.
    const key = `${id}|${this.auth.user()?.id ?? ''}`;
    const fresh = this._loadedFor() !== key || this._groupBuy() === null;
    if (fresh) {
      this._loadedFor.set(key);
      this._groupBuy.set(null);
      this._products.set([]);
      this._proposedProducts.set([]);
      this._order.set(undefined);
      this._loading.set(true);
    }
    this.cart.restoreSentOpenings(this.auth.user()?.id ?? '');
    this._notFound.set(false);
    this._loadFailed.set(null);
    try {
      const [res, order] = await Promise.all([
        this.groupBuys.getGroupBuy(id),
        this.auth.isAuthenticated() ? this.groupBuys.getMyGroupBuyOrder(id) : undefined,
      ]);
      if (generation !== this.generation) return false;
      if (!res.groupBuy) throw new ConnectError('', Code.NotFound);
      this._groupBuy.set(res.groupBuy);
      this._products.set(res.products);
      const proposed = res.proposedProducts ?? [];
      this._proposedProducts.set(proposed);
      this._order.set(order);
      if (!fresh && this.cart.groupBuyId() === id) {
        this.cart.updateProducts(res.products, res.groupBuy.viewerIsVip, proposed);
        this.cart.updateOrder(order, isOpen(res.groupBuy, new Date()));
      } else {
        this.cart.start(id, res.products, order, res.groupBuy.viewerIsVip, proposed);
        // As with a newer order: once nothing can be changed, a kept choice is dropped.
        if (isOpen(res.groupBuy, new Date())) this.cart.restore(this.auth.user()?.id ?? '');
        else this.cart.discardStash();
      }
      return true;
    } catch (err) {
      if (generation !== this.generation || !fresh) return false;
      // A group buy only signed-in people can see (GB-25): the error interceptor already
      // sends the guest to sign in, with the way back. Nothing of it is on screen meanwhile,
      // not even an error: the skeleton stays.
      if (err instanceof ConnectError && err.code === Code.Unauthenticated) return false;
      if (err instanceof ConnectError && err.code === Code.NotFound) this._notFound.set(true);
      else this._loadFailed.set({ reason: loadErrorReason(err) });
      return false;
    } finally {
      if (generation === this.generation) this._loading.set(false);
    }
  }
}
