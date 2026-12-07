import { create } from '@bufbuild/protobuf';
import { Injectable, inject, signal } from '@angular/core';
import { createClient } from '@connectrpc/connect';
import { TransportToken } from '../providers/transport.token';
import { GroupBuyService as GroupBuyServiceDef } from '../api/gen/buygo/v1/groupbuy_pb';
import { Order, LegacyPaymentStatus, OrderSchema } from '../api/gen/buygo/v1/groupbuy_pb';
import { withLoading } from '../utils/with-loading';
import { ToastService } from '../../shared/legacy/ui-toast/toast.service';

@Injectable({ providedIn: 'root' })
export class ManagerService {
  private transport = inject(TransportToken);
  private toast = inject(ToastService);
  private client = createClient(GroupBuyServiceDef, this.transport);

  // State
  orders = signal<Order[]>([]);
  isLoading = signal<boolean>(false);
  error = signal<string | null>(null);

  async loadGroupBuyOrders(groupBuyId: string) {
    await withLoading(
      this.isLoading,
      this.error,
      async () => {
        const res = await this.client.listGroupBuyOrders({ groupBuyId });
        this.orders.set(res.orders);
      },
      {
        onError: () => this.orders.set([]),
      },
    );
  }

  async confirmPayment(orderId: string) {
    // Optimistic update? Or reload. Reload is safer for now.
    // Actually, we can update local state.
    try {
      await this.client.confirmPayment({ orderId, status: LegacyPaymentStatus.CONFIRMED });

      // Update local state
      this.orders.update((orders) =>
        orders.map((o) => {
          if (o.id === orderId) {
            return create(OrderSchema, { ...o, paymentStatus: LegacyPaymentStatus.CONFIRMED });
          }
          return o;
        }),
      );
    } catch (err: unknown) {
      this.toast.show(
        `Failed to confirm payment: ${this.errorMessage(err, 'unknown error')}`,
        'error',
      );
    }
  }
  async batchUpdateStatus(groupBuyId: string, specId: string, targetStatus: number, count: number) {
    try {
      const res = await this.client.batchUpdateStatus({
        groupBuyId,
        specId,
        targetStatus,
        count,
      });
      // Update local state?
      // We likely need to reload the orders to reflect changes in the UI or complex matrix update
      // For now, let the component handle reloading.
      return res;
    } catch (err: unknown) {
      throw new Error(this.errorMessage(err, 'Failed to update status'), { cause: err });
    }
  }

  private errorMessage(err: unknown, fallback: string): string {
    if (err instanceof Error) return err.message;
    return fallback;
  }
}
