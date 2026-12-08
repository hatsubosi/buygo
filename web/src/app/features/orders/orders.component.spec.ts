import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderItemStatus,
  OrderSchema,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { TodoKind, TodoSchema } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { OrdersComponent } from './orders.component';

const due = create(OrderSchema, {
  id: 'o1',
  groupBuyId: 'g1',
  groupBuyTitle: '大阪藥妝',
  items: [{ quantity: 3, status: OrderItemStatus.ORDERED }],
  summary: {
    status: PaymentStatus.PARTIAL,
    payable: 1065n,
    confirmedAmount: 980n,
    difference: 85n,
  },
});
const quiet = create(OrderSchema, {
  id: 'o2',
  groupBuyId: 'g2',
  groupBuyTitle: '韓國文具',
  items: [{ quantity: 1, status: OrderItemStatus.DELIVERED }],
  summary: { status: PaymentStatus.PAID, payable: 100n, confirmedAmount: 100n },
});

async function setup(o: {
  orders?: Order[];
  fail?: boolean;
}): Promise<ComponentFixture<OrdersComponent>> {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: HomeService,
        useValue: {
          todos: () =>
            Promise.resolve([
              create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, groupBuyId: 'g1', amount: 85n }),
            ]),
          groupBuys: () =>
            Promise.resolve([
              create(GroupBuySchema, { id: 'g1', effectiveStatus: LifecycleStatus.CLOSED }),
            ]),
        },
      },
      {
        provide: GroupBuyService,
        useValue: {
          getMyOrders: () =>
            o.fail
              ? Promise.reject(new Error('boom'))
              : Promise.resolve({ orders: o.orders ?? [], total: o.orders?.length ?? 0 }),
        },
      },
      { provide: AuthService, useValue: { whenReady: () => Promise.resolve() } },
    ],
  });
  const fixture = TestBed.createComponent(OrdersComponent);
  await fixture.whenStable();
  fixture.detectChanges();
  return fixture;
}

const root = (f: ComponentFixture<OrdersComponent>) => f.nativeElement as HTMLElement;

describe('OrdersComponent', () => {
  it('lists the orders in the server order with the todo one in a colour block', async () => {
    const f = await setup({ orders: [due, quiet] });
    const cards = root(f).querySelectorAll('a.card');
    expect(cards).toHaveLength(2);
    expect(cards[0].getAttribute('href')).toBe('/g/g1/order');
    expect(cards[0].classList).toContain('card--todo');
    expect(cards[0].querySelector('[data-testid="todo-block"]')?.textContent).toContain(
      '請補款 NT$85',
    );
    expect(cards[1].classList).not.toContain('card--todo');
    expect(root(f).querySelector('#orders-group-buys')?.textContent).toContain('團購 2');
  });

  it('says 還沒有 in the events section', async () => {
    const f = await setup({ orders: [quiet] });
    expect(root(f).querySelector('#orders-events')?.textContent).toContain('活動 0');
    expect(root(f).querySelector('.events-empty')?.textContent).toContain('還沒有');
  });

  it('explains an empty list instead of a blank page', async () => {
    const f = await setup({ orders: [] });
    expect(root(f).querySelector('ui-empty')?.textContent).toContain('還沒有訂單');
    expect(root(f).querySelector('a.card')).toBeNull();
  });

  it('offers a retry when loading fails', async () => {
    const f = await setup({ fail: true });
    expect(root(f).querySelector('ui-load-error')?.textContent).toContain('讀取失敗');
  });
});
