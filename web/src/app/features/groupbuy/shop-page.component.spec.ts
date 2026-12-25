import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  ContactPlatform,
  LifecycleStatus,
  OrganizerContactVisibility,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  OrderItemSchema,
  OrderItemStatus,
  OrderSchema,
  PricingMode,
  ProductSchema,
  ProxyFeeKind,
  type GroupBuy,
  type Order,
  type Product,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { CART_STASH_KEY, GroupBuyCart } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { coverColour } from '../../shared/utils/cover-colour';
import { ProductPageComponent } from './product-page.component';
import { ShopPageComponent } from './shop-page.component';
import { GroupBuyShop } from './shop.store';

const DAY = 24 * 60 * 60 * 1000;

function groupBuy(
  o: { status?: LifecycleStatus; settings?: MessageInitShape<typeof GroupBuySettingsSchema> } = {},
): GroupBuy {
  const status = o.status ?? LifecycleStatus.OPEN;
  return create(GroupBuySchema, {
    id: 'g1',
    status,
    effectiveStatus: status,
    creator: { id: 'u0', displayName: '小安' },
    settings: o.settings ?? {
      title: '2026 冬季東京藥妝零食代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.215',
      deadline: timestampFromDate(new Date(Date.now() + 15 * DAY + 60_000)),
    },
  });
}

// A product without variants (2 per person), one with short spec names, one
// with a long one.
const PRODUCTS: Product[] = [
  create(ProductSchema, {
    id: 'snack',
    name: '白色戀人',
    priceFinal: 320n,
    specs: [
      { id: 's-default', isDefault: true, perPersonLimit: 2, remaining: 10, priceFinal: 320n },
    ],
  }),
  create(ProductSchema, {
    id: 'shirt',
    name: 'HEATTECH',
    priceFinal: 280n,
    specs: [
      { id: 'black-s', name: '黑 S', remaining: 2, priceFinal: 280n },
      { id: 'black-m', name: '黑 M', remaining: 1, priceFinal: 280n },
    ],
  }),
  create(ProductSchema, {
    id: 'lotion',
    name: '化妝水',
    priceFinal: 280n,
    specs: [
      { id: 'refill', name: '清爽型 400ml 大容量補充瓶', priceFinal: 280n },
      { id: 'small', name: '滋潤型', remaining: 8, priceFinal: 300n },
    ],
  }),
];

interface Options {
  gb?: GroupBuy;
  order?: Order;
  signedIn?: boolean;
  productId?: string;
  products?: Product[];
  proposedProducts?: Product[];
  /** How many the member has proposed. */
  proposed?: number;
}

async function setup<T>(component: new () => T, o: Options = {}) {
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({
      groupBuy: o.gb ?? groupBuy(),
      products: o.products ?? PRODUCTS,
      proposedProducts: o.proposedProducts ?? [],
    }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(o.order),
    listMyProposals: vi.fn().mockResolvedValue({ proposals: [], total: o.proposed ?? 0 }),
  };
  const signedIn = signal(o.signedIn ?? false);
  const auth = {
    whenReady: () => Promise.resolve(),
    isAuthenticated: signedIn,
    user: () => (signedIn() ? { id: 'u1' } : null),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: AuthService, useValue: auth },
      {
        provide: ActivatedRoute,
        useValue: {
          paramMap: of(convertToParamMap({ id: 'g1', productId: o.productId ?? 'shirt' })),
        },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const navigateByUrl = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
  const fixture = TestBed.createComponent(component);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const byLabel = (label: string) =>
    el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
  const field = (label: string) =>
    el.querySelector<HTMLInputElement>(`input[aria-label="${label} 數量"]`);
  const click = async (label: string) => {
    byLabel(label)?.click();
    await settle();
  };
  return { el, groupBuys, navigate, navigateByUrl, byLabel, field, click, settle, fixture };
}

afterEach(() => {
  sessionStorage.clear();
});

describe('ShopPageComponent', () => {
  it('shows the state under the name, the facts and the products', async () => {
    const t = await setup(ShopPageComponent);
    expect(t.el.querySelector('h1')?.textContent).toContain('2026 冬季東京藥妝零食代購');
    const header = t.el.querySelector('ui-page-header');
    expect(header?.querySelector('ui-tag')?.textContent?.trim()).toBe('開放中');
    expect(header?.querySelector('[data-testid="state-words"]')?.textContent).toBe(
      '還有 15 天截止',
    );
    const facts = [...t.el.querySelectorAll('[data-testid="facts"] ui-fact')].map((f) => [
      f.querySelector('.k')?.textContent,
      f.querySelector('.v')?.textContent?.trim(),
    ]);
    expect(facts.map((f) => f[0])).toEqual(['截止', '匯率', '主辦']);
    expect(facts[1][1]).toBe('¥1 = NT$0.215');
    expect(facts[2][1]).toBe('小安');
    expect(t.el.querySelectorAll('app-product-card')).toHaveLength(3);
    expect(t.groupBuys.getMyGroupBuyOrder).not.toHaveBeenCalled();
  });

  it('draws a product without a picture in the flat colour of its own ID', async () => {
    const t = await setup(ShopPageComponent);
    const cover = (id: string) =>
      t.el.querySelector<HTMLElement>(`[data-testid="product-${id}"] app-product-image`);
    expect(cover('snack')?.style.background).toBe(coverColour('snack'));
    expect(cover('shirt')?.style.background).toBe(coverColour('shirt'));
    expect(cover('snack')?.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
  });

  it('disables plus at the limit and says why', async () => {
    const t = await setup(ShopPageComponent);
    await t.click('增加 黑 M');
    expect(t.field('黑 M')?.value).toBe('1');
    expect(t.byLabel('增加 黑 M')?.disabled).toBe(true);
    expect(t.el.textContent).toContain('只剩 1');

    // The per-person limit of a product without variants.
    await t.click('增加 白色戀人');
    await t.click('增加 白色戀人');
    expect(t.byLabel('增加 白色戀人')?.disabled).toBe(true);
    expect(t.el.textContent).toContain('每人限購 2');
    expect(t.el.textContent).toContain('3 件');
    // The side sheet speaks to the member, like the next step's: 你選了 3 件.
    const side = t.el.querySelector('ui-summary');
    expect(side?.querySelector('h2')?.textContent).toBe('你選了 3 件');
    expect(side?.getAttribute('aria-label')).toBe('你選的商品');
  });

  it('puts every spec of a product on its own row when one name is long', async () => {
    const t = await setup(ShopPageComponent);
    const specs = (id: string) =>
      t.el.querySelector(`[data-testid="product-${id}"] [data-testid="specs"]`);
    expect(specs('shirt')?.classList.contains('specs--rows')).toBe(false);
    expect(specs('lotion')?.classList.contains('specs--rows')).toBe(true);
  });

  it('shows no spec choice for a product without variants', async () => {
    const t = await setup(ShopPageComponent);
    const card = t.el.querySelector('[data-testid="product-snack"]');
    expect(card?.querySelector('[data-testid="specs"]')).toBeNull();
    expect(card?.querySelectorAll('app-spec-choice')).toHaveLength(1);
    expect(card?.querySelector('.name')).toBeNull();
    expect(card?.textContent).toContain('剩 10 · 每人限購 2');
    expect(card?.querySelector('input[aria-label="白色戀人 數量"]')).not.toBeNull();
  });

  it('lights up the card of a product without variants, and only the spec of one with', async () => {
    const t = await setup(ShopPageComponent);
    const lit = () =>
      [...t.el.querySelectorAll('app-product-card.is-lit')].map((c) =>
        c.getAttribute('data-testid'),
      );
    // A spec cell lights the way every chosen row does (.is-lit); the stepper
    // of a product without variants sits in a card that is lit already.
    const litSpecs = () =>
      [...t.el.querySelectorAll('app-spec-choice.is-lit')].map((s) =>
        s.querySelector('.name')?.textContent?.trim(),
      );
    expect(lit()).toEqual([]);
    expect(litSpecs()).toEqual([]);
    await t.click('增加 黑 S');
    expect(lit()).toEqual([]);
    expect(litSpecs()).toEqual(['黑 S']);
    await t.click('增加 白色戀人');
    expect(lit()).toEqual(['product-snack']);
    expect(litSpecs()).toEqual(['黑 S']);
    await t.click('減少 白色戀人');
    expect(lit()).toEqual([]);
  });

  it('says 剩 N in yellow when 5 or fewer are left, and plainly otherwise', async () => {
    const t = await setup(ShopPageComponent);
    const warn = (testid: string) =>
      [...t.el.querySelectorAll(`[data-testid="${testid}"] ui-tag.tone-warn`)].map((x) =>
        x.textContent?.trim(),
      );
    // 黑 S has 2 left and 黑 M 1; 白色戀人 has 10 and 滋潤型 8; the refill has no cap.
    expect(warn('product-shirt')).toEqual(['剩 2', '剩 1']);
    expect(warn('product-snack')).toEqual([]);
    expect(warn('product-lotion')).toEqual([]);
    // The words around it stay one line: the limit follows the tag.
    expect(t.el.querySelector('[data-testid="product-snack"] .stock')?.textContent?.trim()).toBe(
      '剩 10 · 每人限購 2',
    );
  });

  it('says it in yellow on a product without variants too', async () => {
    const t = await setup(ShopPageComponent, {
      products: [
        create(ProductSchema, {
          id: 'mask',
          name: '保養面膜',
          priceFinal: 484n,
          specs: [{ id: 'm', isDefault: true, remaining: 4, perPersonLimit: 2, priceFinal: 484n }],
        }),
      ],
    });
    const stock = t.el.querySelector('[data-testid="product-mask"] .stock');
    expect(stock?.querySelector('ui-tag.tone-warn')?.textContent?.trim()).toBe('剩 4');
    expect(stock?.textContent?.replace(/\s+/g, ' ').trim()).toBe('剩 4 · 每人限購 2');
  });

  it('allows no change once closed and offers the member their order', async () => {
    const order = create(OrderSchema, {
      id: 'o1',
      items: [create(OrderItemSchema, { specId: 'black-s', quantity: 1 })],
    });
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      order,
      signedIn: true,
    });
    const header = t.el.querySelector('ui-page-header');
    expect(header?.querySelector('ui-tag')?.textContent?.trim()).toBe('已截止');
    expect(header?.querySelector('[data-testid="state-words"]')?.textContent).toBe('無法再下單');
    // Nothing can change, so no stepper is drawn at all (decisions.md 114): what the
    // member ordered is written where the stepper was, and that spec stays lit.
    expect(t.el.querySelectorAll('ui-stepper')).toHaveLength(0);
    expect(
      t.el.querySelectorAll('button[aria-label^="增加"], button[aria-label^="減少"]'),
    ).toHaveLength(0);
    const ordered = [...t.el.querySelectorAll('app-spec-choice')]
      .filter((s) => s.querySelector('.ordered'))
      .map((s) => [
        s.querySelector('.name')?.textContent?.trim(),
        s.querySelector('.ordered')?.textContent?.trim(),
        s.classList.contains('is-lit'),
      ]);
    expect(ordered).toEqual([['黑 S', '已訂 1', true]]);
    expect(
      t.el.querySelector('[data-testid="product-shirt"] ui-tag.picked')?.textContent?.trim(),
    ).toBe('已訂 1');
    expect(t.el.querySelector('ui-summary h2')?.textContent).toBe('已訂 1 件');
    // Few left is no news once nobody can order.
    expect(t.el.querySelectorAll('ui-tag.tone-warn')).toHaveLength(0);
    expect(t.el.querySelector('[data-testid="product-shirt"]')?.textContent).toContain('剩 2');
    expect(t.el.querySelector('a[href="/g/g1/order"]')?.textContent).toContain('查看我的訂單');
  });

  it('tags a draft and an archived one plainly, not with the stamp of a result', async () => {
    for (const [status, label] of [
      [LifecycleStatus.DRAFT, '草稿'],
      [LifecycleStatus.ARCHIVED, '已封存'],
      [LifecycleStatus.CLOSED, '已截止'],
    ] as const) {
      TestBed.resetTestingModule();
      const t = await setup(ShopPageComponent, { gb: groupBuy({ status }) });
      const tag = t.el.querySelector('ui-page-header ui-tag');
      expect(tag?.textContent?.trim()).toBe(label);
      expect(tag?.classList.contains('tone-closed')).toBe(label === '已截止');
    }
  });

  it('treats a deadline passed while open as closed', async () => {
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({
        settings: { title: '過期', deadline: timestampFromDate(new Date(Date.now() - 1000)) },
      }),
    });
    expect(t.el.textContent).toContain('無法再下單');
    expect(t.byLabel('增加 黑 S')).toBeNull();
    expect(t.el.querySelectorAll('ui-stepper')).toHaveLength(0);
  });

  it('sends a guest to sign in and keeps the selection for the way back', async () => {
    const t = await setup(ShopPageComponent);
    await t.click('增加 黑 S');
    const next = Array.from(t.el.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('下一步'),
    );
    next?.click();
    expect(t.navigate).toHaveBeenCalledWith(['/login'], { queryParams: { redirect: '/g/g1' } });
    expect(JSON.parse(sessionStorage.getItem(CART_STASH_KEY) ?? '{}')).toEqual({
      groupBuyId: 'g1',
      userId: '',
      quantities: [['black-s', 1]],
    });
  });

  it('restores the kept selection after signing in', async () => {
    sessionStorage.setItem(
      CART_STASH_KEY,
      JSON.stringify({ groupBuyId: 'g1', quantities: [['black-s', 2]] }),
    );
    const t = await setup(ShopPageComponent, { signedIn: true });
    expect(t.field('黑 S')?.value).toBe('2');
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
  });

  it('does not give a selection kept for another user to the one signed in now', async () => {
    sessionStorage.setItem(
      CART_STASH_KEY,
      JSON.stringify({ groupBuyId: 'g1', userId: 'u9', quantities: [['black-s', 2]] }),
    );
    const t = await setup(ShopPageComponent, { signedIn: true });
    expect(t.field('黑 S')?.value).toBe('0');
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
  });

  it('goes on to the notice while it is not agreed, else to pickup and contact', async () => {
    const t = await setup(ShopPageComponent, {
      signedIn: true,
      gb: groupBuy({
        settings: {
          title: '有注意事項',
          noticeText: '請先讀',
          deadline: timestampFromDate(new Date(Date.now() + DAY * 3)),
        },
      }),
    });
    await t.click('增加 黑 S');
    const next = () =>
      Array.from(t.el.querySelectorAll('button')).find((b) => b.textContent?.includes('下一步'));
    expect(next()?.textContent).toContain('下一步：注意事項');
    next()?.click();
    expect(t.navigateByUrl).toHaveBeenCalledWith('/g/g1/notice');
  });

  it('cannot go on with nothing chosen', async () => {
    const t = await setup(ShopPageComponent, { signedIn: true });
    const next = Array.from(t.el.querySelectorAll<HTMLButtonElement>('button')).filter((b) =>
      b.textContent?.includes('下一步'),
    );
    expect(next.length).toBeGreaterThan(0);
    expect(next.every((b) => b.disabled)).toBe(true);
  });
});

describe('ProductPageComponent', () => {
  it('shares the selection with the list', async () => {
    const t = await setup(ProductPageComponent, { productId: 'shirt' });
    expect(t.el.querySelector('h1')?.textContent).toContain('HEATTECH');
    // The way back is named after the group buy it goes to.
    const back = t.el.querySelector('ui-page-header a');
    expect(back?.textContent?.trim()).toBe('2026 冬季東京藥妝零食代購');
    expect(back?.getAttribute('href')).toBe('/g/g1');
    const lit = () =>
      [...t.el.querySelectorAll('app-spec-choice.is-lit')].map(
        (s) => s.querySelector('.name')?.textContent,
      );
    expect(lit()).toEqual([]);
    await t.click('增加 黑 S');
    expect(lit()).toEqual(['黑 S']);
    expect(TestBed.inject(GroupBuyCart).quantity('black-s')).toBe(1);
    expect(t.el.textContent).toContain('這項商品已選 1 件 · NT$280');
    expect(t.el.querySelector('.bar[role=region]')?.getAttribute('aria-label')).toBe('你選的商品');
    expect(t.el.textContent).toContain('共 1 件 NT$280');

    const list = TestBed.createComponent(ShopPageComponent);
    list.detectChanges();
    await list.whenStable();
    list.detectChanges();
    const field = (list.nativeElement as HTMLElement).querySelector<HTMLInputElement>(
      'input[aria-label="黑 S 數量"]',
    );
    expect(field?.value).toBe('1');
  });

  it('says the group buy is closed and draws no stepper', async () => {
    const order = create(OrderSchema, {
      id: 'o1',
      items: [create(OrderItemSchema, { specId: 'black-s', quantity: 1 })],
    });
    const t = await setup(ProductPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      order,
      signedIn: true,
      productId: 'shirt',
    });
    const tag = t.el.querySelector('.info ui-page-header ui-tag');
    expect(tag?.textContent?.trim()).toBe('已截止');
    expect(tag?.classList.contains('tone-closed')).toBe(true);
    expect(t.el.querySelector('[data-testid="state-words"]')?.textContent).toBe('無法再下單');
    expect(t.el.querySelectorAll('ui-stepper')).toHaveLength(0);
    const rows = [...t.el.querySelectorAll('app-spec-choice')].map((s) => [
      s.querySelector('.name')?.textContent?.trim(),
      s.querySelector('.ordered')?.textContent?.trim() ?? null,
      s.classList.contains('is-lit'),
    ]);
    expect(rows).toEqual([
      ['黑 S', '已訂 1', true],
      ['黑 M', null, false],
    ]);
    expect(t.el.querySelectorAll('ui-tag.tone-warn')).toHaveLength(0);
    // The bar speaks of what was ordered, not of choosing.
    expect(t.el.querySelector('.bar')?.textContent).toContain('這項商品已訂 1 件 · NT$280');
    expect(t.el.querySelector('.bar')?.textContent).not.toContain('已選');
  });

  it('shows no count in the bar of a closed group buy the member did not order from', async () => {
    const t = await setup(ProductPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      productId: 'shirt',
    });
    expect(t.el.querySelector('.bar .sum')).toBeNull();
    expect(t.el.querySelector('.bar button')?.textContent?.trim()).toBe('回到商品清單');
  });

  it('shows no count either when the member ordered other products but none of this one', async () => {
    const order = create(OrderSchema, {
      id: 'o1',
      items: [create(OrderItemSchema, { specId: 's-default', quantity: 2 })],
    });
    const t = await setup(ProductPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      order,
      signedIn: true,
      productId: 'shirt',
    });
    expect(t.el.querySelector('.bar .sum')).toBeNull();
    expect(t.el.querySelector('.bar')?.textContent).not.toContain('已訂 0');
  });

  it('has no closed tag and says 剩 N in yellow while it is open', async () => {
    const t = await setup(ProductPageComponent, { productId: 'shirt' });
    expect(t.el.querySelector('.info ui-page-header ui-tag')).toBeNull();
    const notes = [...t.el.querySelectorAll('app-spec-choice .note')].map((n) =>
      n.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(notes).toEqual(['NT$280 · 剩 2', 'NT$280 · 剩 1']);
    expect(
      [...t.el.querySelectorAll('app-spec-choice ui-tag.tone-warn')].map((x) =>
        x.textContent?.trim(),
      ),
    ).toEqual(['剩 2', '剩 1']);
  });

  it('draws the product page picture in the same colour as the card', async () => {
    const t = await setup(ProductPageComponent, { productId: 'shirt' });
    const cover = t.el.querySelector<HTMLElement>('app-product-image');
    expect(cover?.style.background).toBe(coverColour('shirt'));
  });

  it('says so when the product is not in the group buy', async () => {
    const t = await setup(ProductPageComponent, { productId: 'gone' });
    expect(t.el.textContent).toContain('找不到這項商品');
  });
});

describe('the organizer contacts on the group buy page (GB-23)', () => {
  const settings = (visibility: OrganizerContactVisibility) => ({
    title: '2026 冬季東京藥妝零食代購',
    sourceCurrency: 'JPY',
    exchangeRate: '0.215',
    organizerContacts: {
      visibility,
      contacts: [{ label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' }],
    },
  });
  const contactsOn = (el: HTMLElement) => el.querySelector('[data-testid="organizer-contacts"]');

  it('shows them to a guest when they are set to everyone', async () => {
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ settings: settings(OrganizerContactVisibility.EVERYONE) }),
    });
    expect(contactsOn(t.el)?.querySelector('h2')?.textContent).toBe('主辦人聯絡方式');
    expect(contactsOn(t.el)?.querySelector('li')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      '小安 LINE · an_buygo',
    );
  });

  it('says how many there are beside the organizer, and goes to them from there', async () => {
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ settings: settings(OrganizerContactVisibility.EVERYONE) }),
    });
    const link = t.el.querySelector<HTMLButtonElement>('[data-testid="facts"] button');
    expect(link?.textContent?.trim()).toBe('聯絡方式 1 個');
    expect(link?.closest('ui-fact')?.querySelector('.k')?.textContent).toBe('主辦');
    const contacts = t.el.querySelector<HTMLElement>('app-organizer-contacts');
    const scrolled = vi.fn();
    if (contacts) contacts.scrollIntoView = scrolled;
    link?.click();
    t.fixture.detectChanges();
    expect(scrolled).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' });
    expect(document.activeElement).toBe(contacts);
    // A frame shows where the page landed, and is gone when its animation ends.
    expect(contacts?.classList.contains('arrived')).toBe(true);
    contacts?.dispatchEvent(new Event('animationend'));
    t.fixture.detectChanges();
    expect(contacts?.classList.contains('arrived')).toBe(false);
  });

  it('goes to them at once for someone who asked for less motion', async () => {
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ settings: settings(OrganizerContactVisibility.EVERYONE) }),
    });
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('prefers-reduced-motion') }));
    const contacts = t.el.querySelector<HTMLElement>('app-organizer-contacts');
    const scrolled = vi.fn();
    if (contacts) contacts.scrollIntoView = scrolled;
    try {
      t.el.querySelector<HTMLButtonElement>('[data-testid="facts"] button')?.click();
    } finally {
      vi.unstubAllGlobals();
    }
    expect(scrolled).toHaveBeenCalledWith({ block: 'center', behavior: 'auto' });
    expect(document.activeElement).toBe(contacts);
  });

  it('does not show participants-only contacts, even to someone the server sent them to', async () => {
    // A manager or a member with an order is sent them; they belong to the order page.
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ settings: settings(OrganizerContactVisibility.PARTICIPANTS) }),
      signedIn: true,
    });
    expect(contactsOn(t.el)).toBeNull();
    expect(t.el.querySelector('[data-testid="facts"] button')).toBeNull();
    expect(t.el.textContent).not.toContain('an_buygo');
    expect(t.el.textContent).not.toContain('主辦人聯絡方式');
  });

  it('shows nothing when there are none', async () => {
    const t = await setup(ShopPageComponent);
    expect(contactsOn(t.el)).toBeNull();
    expect(t.el.textContent).not.toContain('主辦人聯絡方式');
  });
});

// VP-08: managers are sent the VIP rate and prices without being VIPs; only
// viewerIsVip decides what a screen shows.
describe('VIP prices', () => {
  const products = [
    create(ProductSchema, {
      id: 'shirt',
      name: 'HEATTECH',
      priceFinal: 280n,
      vipPriceFinal: 240n,
      specs: [{ id: 'black-s', name: '黑 S', remaining: 9, priceFinal: 280n, vipPriceFinal: 240n }],
    }),
    create(ProductSchema, {
      id: 'gift',
      name: '贈品',
      priceFinal: 50n,
      vipPriceFinal: 0n,
      specs: [{ id: 'gift-s', isDefault: true, priceFinal: 50n, vipPriceFinal: 0n }],
    }),
  ];
  const gb = (viewerIsVip: boolean, canManage = false) =>
    create(GroupBuySchema, { ...groupBuy(), vipExchangeRate: '0.18', viewerIsVip, canManage });
  const price = (el: HTMLElement, id: string) =>
    el.querySelector(`[data-testid="product-${id}"] .price`)?.textContent?.trim();
  const facts = (el: HTMLElement) =>
    [...el.querySelectorAll('[data-testid="facts"] ui-fact')].map((f) =>
      f.textContent?.replace(/\s+/g, ' ').trim(),
    );

  it('shows a VIP their own price and rate, a price of 0 included', async () => {
    const t = await setup(ShopPageComponent, { gb: gb(true), products });
    expect(price(t.el, 'shirt')).toBe('VIP 價 NT$240');
    expect(price(t.el, 'gift')).toBe('VIP 價 NT$0');
    expect(facts(t.el).join()).toContain('VIP 匯率');
    expect(facts(t.el).join()).toContain('NT$0.18');
    await t.click('增加 黑 S');
    await t.click('增加 贈品');
    expect(t.el.querySelector('ui-summary')?.textContent).toContain('240');
    expect(t.el.querySelector('ui-summary')?.textContent).not.toContain('280');
  });

  it('shows someone who is not a VIP, a manager included, the normal price', async () => {
    const t = await setup(ShopPageComponent, { gb: gb(false, true), products });
    expect(price(t.el, 'shirt')).toBe('NT$280');
    expect(price(t.el, 'gift')).toBe('NT$50');
    expect(t.el.textContent).not.toContain('VIP');
    await t.click('增加 黑 S');
    expect(t.el.querySelector('ui-summary')?.textContent).toContain('280');
  });

  // The label and the amount each stay whole; where both do not fit, the
  // label takes its own line above.
  it('keeps the label and the amount apart, neither one breaking', async () => {
    const t = await setup(ShopPageComponent, { gb: gb(true), products });
    const el = t.el.querySelector<HTMLElement>(
      '[data-testid="product-shirt"] .price',
    ) as HTMLElement;
    expect(getComputedStyle(el).flexWrap).toBe('wrap');
    const parts = [...el.querySelectorAll<HTMLElement>('span')];
    expect(parts.map((s) => s.textContent)).toEqual(['VIP 價', 'NT$240']);
    expect(parts.map((s) => getComputedStyle(s).whiteSpace)).toEqual(['nowrap', 'nowrap']);
  });

  it("says VIP 價 on the product's page too", async () => {
    const t = await setup(ProductPageComponent, { gb: gb(true), products });
    expect(t.el.querySelector('.price')?.textContent?.trim()).toBe('VIP 價 NT$240');
    expect(t.el.querySelector('app-spec-choice')?.textContent).toContain('VIP 價 NT$240');
  });
});

// VP-03: lines already ordered keep their price; only what is added costs
// today's.
describe('an order with lines at an earlier price', () => {
  const tee = (priceFinal: bigint, vipPriceFinal?: bigint) => [
    create(ProductSchema, {
      id: 'shirt',
      name: 'HEATTECH',
      priceFinal,
      vipPriceFinal,
      specs: [{ id: 'black-s', name: '黑 S', priceFinal, vipPriceFinal }],
    }),
  ];
  const line = (id: string, unitPrice: bigint | undefined, quantity: number, second: number) =>
    create(OrderItemSchema, {
      id,
      specId: 'black-s',
      quantity,
      unitPrice,
      status: OrderItemStatus.UNORDERED,
      orderedAt: { seconds: BigInt(second) },
    });
  const order = (goodsAmount: bigint, ...items: ReturnType<typeof line>[]) =>
    create(OrderSchema, { id: 'o1', goodsAmount, items });
  const vip = (status = LifecycleStatus.OPEN) =>
    create(GroupBuySchema, { ...groupBuy({ status }), vipExchangeRate: '0.21', viewerIsVip: true });
  const total = (el: HTMLElement) => el.querySelector('ui-summary')?.textContent;
  const bought = order(430n, line('a', 215n, 2, 1));

  it("shows a new VIP the amount of the order, and today's price for more", async () => {
    const t = await setup(ShopPageComponent, {
      gb: vip(),
      products: tee(215n, 210n),
      order: bought,
      signedIn: true,
    });
    expect(total(t.el)).toContain('430');
    expect(total(t.el)).not.toContain('420');
    await t.click('增加 黑 S');
    expect(total(t.el)).toContain('640');
    expect(total(t.el)).not.toContain('630');
  });

  it('says on a closed page what was in fact ordered', async () => {
    const t = await setup(ProductPageComponent, {
      gb: vip(LifecycleStatus.CLOSED),
      products: tee(215n, 210n),
      order: bought,
      signedIn: true,
    });
    expect(t.el.querySelector('.bar')?.textContent).toContain('這項商品已訂 2 件 · NT$430');
    expect(t.el.querySelector('.bar')?.textContent).toContain('共 2 件 NT$430');
  });

  // The order is read again on coming back: what it holds now is what counts.
  it('takes a newer order on a closed page: a failed line is no longer held', async () => {
    const lines = [line('a', 215n, 1, 1), line('b', 215n, 1, 2)];
    const t = await setup(ProductPageComponent, {
      gb: vip(LifecycleStatus.CLOSED),
      products: tee(215n, 210n),
      order: order(430n, ...lines),
      signedIn: true,
    });
    expect(t.el.querySelector('.bar')?.textContent).toContain('這項商品已訂 2 件 · NT$430');
    // A new read: line b is now failed, the one already on screen is untouched.
    const failed = line('b', 215n, 1, 2);
    failed.status = OrderItemStatus.FAILED;
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(order(215n, lines[0], failed));
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    const bar = t.el.querySelector('.bar')?.textContent;
    expect(bar).toContain('這項商品已訂 1 件 · NT$215');
    expect(bar).toContain('共 1 件 NT$215');
  });

  it('keeps an unsaved change on an open page and prices it on the newer order', async () => {
    const lines = [line('a', 215n, 1, 1), line('b', 215n, 1, 2)];
    const t = await setup(ShopPageComponent, {
      products: tee(210n),
      order: order(430n, ...lines),
      signedIn: true,
    });
    await t.click('增加 黑 S');
    expect(total(t.el)).toContain('640');
    // A new read: line b is now failed, the one already on screen is untouched.
    const failed = line('b', 215n, 1, 2);
    failed.status = OrderItemStatus.FAILED;
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(order(215n, lines[0], failed));
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    // Still 3 wanted: the 1 held at 215 and 2 more at today's 210.
    expect(t.field('黑 S')?.value).toBe('3');
    expect(total(t.el)).toContain('635');
  });

  const wholeOrder = () => {
    const gb = groupBuy();
    if (gb.settings) gb.settings.pricingMode = PricingMode.WHOLE_ORDER;
    return gb;
  };

  it("labels a whole-order page's per-product figure as an estimate", async () => {
    const t = await setup(ProductPageComponent, {
      gb: wholeOrder(),
      products: tee(210n),
      order: order(431n, line('a', undefined, 2, 1)),
      signedIn: true,
    });
    const bar = () => t.el.querySelector('.bar')?.textContent;
    expect(bar()).toContain('這項商品已選 2 件 · NT$420（估計）');
    // The order's own total until something changes.
    expect(bar()).toContain('共 2 件 NT$431');
    expect(bar()).not.toContain('NT$431（估計）');
    await t.click('增加 黑 S');
    expect(bar()).toContain('共 3 件 NT$630（估計）');
  });

  it('has no estimate label on a per-item page', async () => {
    const t = await setup(ProductPageComponent, {
      products: tee(210n),
      order: bought,
      signedIn: true,
    });
    await t.click('增加 黑 S');
    expect(t.el.querySelector('.bar')?.textContent).not.toContain('估計');
  });

  it('does the same for anyone after the rate changed', async () => {
    const t = await setup(ShopPageComponent, {
      products: tee(210n),
      order: bought,
      signedIn: true,
    });
    expect(total(t.el)).toContain('430');
    await t.click('增加 黑 S');
    expect(total(t.el)).toContain('640');
  });

  it('is plain multiplication when nothing changed', async () => {
    const t = await setup(ShopPageComponent, {
      products: tee(215n),
      order: bought,
      signedIn: true,
    });
    expect(total(t.el)).toContain('430');
    await t.click('增加 黑 S');
    expect(total(t.el)).toContain('645');
  });

  it("shows a whole-order order's own amount until a quantity changes", async () => {
    const t = await setup(ShopPageComponent, {
      products: tee(210n),
      order: order(431n, line('a', undefined, 2, 1)),
      signedIn: true,
    });
    expect(total(t.el)).toContain('431');
    await t.click('增加 黑 S');
    expect(total(t.el)).toContain('630');
  });
});

// A closed group buy takes no change: whatever was chosen and not sent is gone.
describe('an unsaved choice once the group buy has closed', () => {
  const tee = [
    create(ProductSchema, {
      id: 'shirt',
      name: 'HEATTECH',
      priceFinal: 210n,
      specs: [{ id: 'black-s', name: '黑 S', priceFinal: 210n }],
    }),
  ];
  const held = () =>
    create(OrderSchema, {
      id: 'o1',
      goodsAmount: 430n,
      items: [{ id: 'a', specId: 'black-s', quantity: 2, unitPrice: 215n }],
    });
  const summary = (el: HTMLElement) => el.querySelector('ui-summary')?.textContent;

  it('is dropped by a newer read, which shows what the order holds', async () => {
    const t = await setup(ShopPageComponent, { products: tee, order: held(), signedIn: true });
    await t.click('增加 黑 S');
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy({ status: LifecycleStatus.CLOSED }),
      products: tee,
    });
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    const cart = TestBed.inject(GroupBuyCart);
    expect(cart.quantity('black-s')).toBe(2);
    expect(cart.changed()).toBe(false);
    expect(cart.estimate()).toBe(430n);
  });

  it('is not put back after signing in', async () => {
    sessionStorage.setItem(
      CART_STASH_KEY,
      JSON.stringify({ groupBuyId: 'g1', userId: '', quantities: [['black-s', 5]] }),
    );
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      products: tee,
      order: held(),
      signedIn: true,
    });
    expect(summary(t.el)).toContain('2 件');
    expect(summary(t.el)).toContain('430');
    expect(summary(t.el)).not.toContain('1,060');
    expect(TestBed.inject(GroupBuyCart).quantity('black-s')).toBe(2);
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
  });
});

// The estimate counts held pieces at their own price, so a card that shows
// another price says why.
/** What is between the braces of the first `at` rule, without scoping attributes and spaces. */
function blockOf(css: string, at: string): string {
  const start = css.indexOf(at);
  if (start < 0) return '';
  const open = css.indexOf('{', start);
  let depth = 0;
  for (let i = open; i < css.length; i++) {
    if (css[i] === '{') depth++;
    else if (css[i] === '}' && --depth === 0) {
      return css.slice(open + 1, i).replace(/\[[^\]]*\]|\s+/g, '');
    }
  }
  return '';
}

describe('the product list under 360px', () => {
  it('puts each named spec on a row of its own and the stepper under the price', async () => {
    await setup(ShopPageComponent);
    // jsdom applies no media query: read the rules inside it.
    const css = [...document.querySelectorAll('style')].map((s) => s.textContent).join('\n');
    const rules = blockOf(css, '@media (max-width: 359px)');
    expect(rules).toContain('.specs{grid-template-columns:minmax(0,1fr);}');
    expect(rules).toContain('.meta{grid-column:2/-1;}');
    expect(rules).toContain('.end{grid-row:3;grid-column:2/-1;justify-self:end;margin-top:8px;}');
  });

  it('lets − and ＋ narrow to 40px in a named spec cell, and in no other stepper', async () => {
    const t = await setup(ShopPageComponent);
    const step = (card: string) =>
      getComputedStyle(t.el.querySelector(`[data-testid="product-${card}"] .step`)!);
    expect(step('shirt').flexShrink).toBe('1');
    expect(step('shirt').minWidth).toBe('40px');
    // A product without specs has its stepper in the row, not in a cell.
    expect(step('snack').minWidth).not.toBe('40px');
  });
});

describe('held pieces at another price than today', () => {
  const tee = (priceFinal: bigint, vipPriceFinal?: bigint, isDefault = false) => [
    create(ProductSchema, {
      id: 'shirt',
      name: 'HEATTECH',
      priceFinal,
      vipPriceFinal,
      specs: [
        { id: 'black-s', name: isDefault ? '' : '黑 S', isDefault, priceFinal, vipPriceFinal },
      ],
    }),
  ];
  const order = create(OrderSchema, {
    id: 'o1',
    goodsAmount: 660n,
    items: [{ id: 'a', specId: 'black-s', quantity: 2, unitPrice: 330n }],
  });
  const note = '已訂的 2 件照下單時的單價';
  const vip = create(GroupBuySchema, {
    ...groupBuy(),
    vipExchangeRate: '0.2',
    viewerIsVip: true,
  });

  for (const [what, isDefault] of [
    ['a named spec', false],
    ['a plain product', true],
  ] as const) {
    it(`says so by ${what}, on the list and on the product's page`, async () => {
      for (const page of [ShopPageComponent, ProductPageComponent]) {
        const t = await setup<object>(page, {
          gb: vip,
          products: tee(330n, 300n, isDefault),
          order,
          signedIn: true,
        });
        expect(t.el.textContent?.split(note)).toHaveLength(2);
        // 「單價」 does not break in two on a narrow phone.
        expect([...t.el.querySelectorAll('.kept')].map((e) => e.textContent)).toContain(
          '下單時的單價',
        );
        TestBed.resetTestingModule();
      }
    });
  }

  it('names the spec under the cells on the list, so the cells stay level', async () => {
    const t = await setup(ShopPageComponent, {
      gb: vip,
      products: tee(330n, 300n),
      order,
      signedIn: true,
    });
    expect(t.el.querySelector('app-product-card .held')?.textContent?.trim()).toBe(`黑 S：${note}`);
    expect(t.el.querySelector('app-spec-choice')?.textContent).not.toContain('照下單時的單價');
  });

  it('counts the pieces still held, not failed ones', async () => {
    const mixed = create(OrderSchema, {
      id: 'o1',
      goodsAmount: 660n,
      items: [
        { id: 'a', specId: 'black-s', quantity: 2, unitPrice: 330n },
        {
          id: 'b',
          specId: 'black-s',
          quantity: 1,
          unitPrice: 330n,
          status: OrderItemStatus.FAILED,
        },
      ],
    });
    const t = await setup(ShopPageComponent, {
      gb: vip,
      products: tee(330n, 300n),
      order: mixed,
      signedIn: true,
    });
    expect(t.el.textContent).toContain(note);
    expect(t.el.textContent).not.toContain('已訂的 3 件');
  });

  it('says nothing for lines with no price of their own (whole-order) or only failed ones', async () => {
    const whole = create(OrderSchema, {
      id: 'o1',
      goodsAmount: 660n,
      items: [{ id: 'a', specId: 'black-s', quantity: 2 }],
    });
    const failed = create(OrderSchema, {
      id: 'o1',
      goodsAmount: 0n,
      items: [
        {
          id: 'a',
          specId: 'black-s',
          quantity: 2,
          unitPrice: 330n,
          status: OrderItemStatus.FAILED,
        },
      ],
    });
    for (const held of [whole, failed]) {
      const t = await setup(ShopPageComponent, {
        gb: vip,
        products: tee(330n, 300n),
        order: held,
        signedIn: true,
      });
      expect(t.el.textContent).not.toContain('照下單時的單價');
      TestBed.resetTestingModule();
    }
  });

  it("says nothing when they are at today's price, or nothing is held", async () => {
    for (const held of [order, undefined]) {
      const t = await setup(ShopPageComponent, {
        products: tee(330n),
        order: held,
        signedIn: true,
      });
      expect(t.el.textContent).not.toContain('照下單時的單價');
      TestBed.resetTestingModule();
    }
  });
});

describe('ShopPageComponent with a product the member proposed', () => {
  const order = () =>
    create(OrderSchema, {
      id: 'o1',
      groupBuyId: 'g1',
      goodsAmount: 680n,
      items: [
        create(OrderItemSchema, {
          id: 'i1',
          specId: 's-default',
          quantity: 1,
          unitPrice: 320n,
          status: OrderItemStatus.UNORDERED,
        }),
        create(OrderItemSchema, {
          id: 'i2',
          specId: 'px-s',
          productName: '限定玩偶',
          specName: '紅',
          quantity: 2,
          unitPrice: 180n,
          status: OrderItemStatus.UNORDERED,
          memberProposed: true,
        }),
      ],
    });

  it('shows it as a row of the summary, not among the products, and keeps the way on', async () => {
    const t = await setup(ShopPageComponent, { signedIn: true, order: order() });
    const side = t.el.querySelector('ui-summary');
    expect(side?.querySelector('h2')?.textContent).toBe('你選了 3 件');
    expect(side?.textContent).toContain('限定玩偶・紅 ×2');
    expect(side?.textContent).toContain('含你提出的商品');
    expect(t.el.querySelectorAll('app-product-card')).toHaveLength(3);
    await t.click('減少 白色戀人');
    expect(side?.querySelector('h2')?.textContent).toBe('你選了 2 件');
    expect(side?.textContent).toContain('NT$360');
    expect(side?.querySelector<HTMLButtonElement>('button')?.disabled).toBe(false);
    expect(TestBed.inject(GroupBuyCart).desired()).toEqual([{ specId: 's-default', quantity: 0 }]);
  });

  it('prices a whole-order line from the proposed products, on every read', async () => {
    const wholeOrder = order();
    wholeOrder.items[1].unitPrice = undefined;
    const proposed = (priceFinal: bigint) =>
      create(ProductSchema, { id: 'px', specs: [{ id: 'px-s', priceFinal }] });
    const t = await setup(ShopPageComponent, {
      signedIn: true,
      order: wholeOrder,
      proposedProducts: [proposed(150n)],
    });
    const side = t.el.querySelector('ui-summary');
    await t.click('增加 黑 M');
    // 320 + 280 listed, 2 × 150 proposed.
    expect(side?.textContent).toContain('NT$900');
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy(),
      products: PRODUCTS,
      proposedProducts: [proposed(200n)],
    });
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    expect(side?.textContent).toContain('NT$1,000');
  });

  it("counts and prices them in the bar of another product's page", async () => {
    const wholeOrder = order();
    wholeOrder.items[1].unitPrice = undefined;
    const t = await setup(ProductPageComponent, {
      signedIn: true,
      order: wholeOrder,
      proposedProducts: [
        create(ProductSchema, { id: 'px', specs: [{ id: 'px-s', priceFinal: 150n }] }),
      ],
    });
    await t.click('增加 黑 M');
    const bar = t.el.querySelector('.bar')?.textContent;
    // 1 + 1 listed and 2 proposed; 320 + 280 + 2 × 150.
    expect(bar).toContain('共 4 件 NT$900');
    expect(bar).toContain('這項商品已選 1 件 · NT$280');
  });

  it('says nothing about proposed products without one', async () => {
    const t = await setup(ShopPageComponent);
    expect(t.el.textContent).not.toContain('含你提出的商品');
  });
});

describe('ShopPageComponent in a group buy that takes proposals', () => {
  const taking = (o: { status?: LifecycleStatus; open?: boolean; feeKind?: ProxyFeeKind } = {}) =>
    groupBuy({
      status: o.status,
      settings: {
        title: '東京代購',
        proxy: {
          proposalsOpen: o.open ?? true,
          feeKind: o.feeKind ?? ProxyFeeKind.FIXED,
          feeAmount: 100n,
        },
      },
    });
  const block = (el: HTMLElement) => el.querySelector('ui-sheet.propose');
  const link = (el: HTMLElement) => el.querySelector<HTMLAnchorElement>('a.mine');

  it('offers to propose under the products, with the fee', async () => {
    const t = await setup(ShopPageComponent, { gb: taking() });
    const sheet = block(t.el);
    expect(sheet?.textContent).toContain('提出想買的商品');
    expect(sheet?.textContent).toContain(
      '找不到想要的？貼上來源連結，主辦人接受後會加進你的訂單。',
    );
    expect(sheet?.textContent).toContain('提出的商品每件另收代購費 NT$100');
    TestBed.resetTestingModule();
    const free = await setup(ShopPageComponent, { gb: taking({ feeKind: ProxyFeeKind.NONE }) });
    expect(block(free.el)?.textContent).not.toContain('代購費');
  });

  it.each([
    ['the switch is off', { open: false }],
    ['it is closed', { status: LifecycleStatus.CLOSED }],
  ])('offers nothing when %s', async (_, o) => {
    const t = await setup(ShopPageComponent, { gb: taking(o) });
    expect(block(t.el)).toBeNull();
  });

  it('does not say there is no product while proposals are open', async () => {
    const t = await setup(ShopPageComponent, { gb: taking(), products: [] });
    expect(t.el.textContent).not.toContain('這個團購還沒有商品');
    expect(block(t.el)).not.toBeNull();
    TestBed.resetTestingModule();
    const closed = await setup(ShopPageComponent, {
      gb: taking({ status: LifecycleStatus.CLOSED }),
      products: [],
    });
    expect(closed.el.textContent).toContain('這個團購還沒有商品');
  });

  it('takes a member to the form', async () => {
    const t = await setup(ShopPageComponent, { gb: taking(), signedIn: true });
    block(t.el)?.querySelector('button')?.click();
    expect(t.navigateByUrl).toHaveBeenCalledWith('/g/g1/proposals/new');
  });

  it('sends a guest to sign in and back to the form, keeping the choice', async () => {
    const t = await setup(ShopPageComponent, { gb: taking() });
    await t.click('增加 黑 M');
    block(t.el)?.querySelector('button')?.click();
    expect(t.navigate).toHaveBeenCalledWith(['/login'], {
      queryParams: { redirect: '/g/g1/proposals/new' },
    });
    expect(sessionStorage.getItem(CART_STASH_KEY)).toContain('black-m');
    expect(t.groupBuys.listMyProposals).not.toHaveBeenCalled();
  });

  it('links to what the member proposed, with the count, the switch on or off', async () => {
    const t = await setup(ShopPageComponent, {
      gb: taking({ open: false }),
      signedIn: true,
      proposed: 3,
    });
    expect(link(t.el)?.textContent?.trim()).toBe('我提出的商品（3）');
    expect(link(t.el)?.getAttribute('href')).toBe('/g/g1/proposals');
    expect(t.groupBuys.listMyProposals).toHaveBeenCalledWith('g1', 0, 1);
  });

  it('has no link without a proposal', async () => {
    const t = await setup(ShopPageComponent, { gb: taking(), signedIn: true });
    expect(link(t.el)).toBeNull();
  });
});

describe('ProductPageComponent with a proxy fee on the order', () => {
  /** One proposed product at NT$2,720 with its 82 of fee, and nothing chosen. */
  const saved = create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    goodsAmount: 2720n,
    proxyFee: 82n,
    items: [
      { specId: 'px', quantity: 1, unitPrice: 2720n, unitProxyFee: 82n, memberProposed: true },
    ],
  });

  it('adds the saved fee to the bar, and says it is left out once the choice changes', async () => {
    const t = await setup(ProductPageComponent, {
      order: saved,
      signedIn: true,
      productId: 'shirt',
    });
    const big = () => t.el.querySelector('.bar .big')?.textContent?.trim();
    expect(big()).toBe('共 1 件 NT$2,802（含代購費）');
    await t.click('增加 黑 M');
    expect(big()).toContain('代購費另計');
    expect(big()).not.toContain('含代購費');
  });
});

describe('a bundle product', () => {
  const box = create(ProductSchema, {
    id: 'box',
    name: '公仔盒',
    priceOriginal: '12000',
    priceFinal: 2640n,
    bundle: {
      maxBundles: 4,
      priceTotal: 2640n,
      vipPriceTotal: 2400n,
      bundles: [
        { id: 'b1', number: 1 },
        { id: 'b2', number: 2 },
        { id: 'b3', number: 3, failed: true },
      ],
    },
    specs: [
      { id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 6 },
      { id: 'b', name: 'B 款', priceFinal: 220n, bundleQuantity: 6 },
    ],
  });
  const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim();

  it('has no stepper on the group-buy page and says how many bundles are open', async () => {
    const t = await setup(ShopPageComponent, { products: [box] });
    const card = t.el.querySelector('[data-testid="product-box"]');
    expect(card?.querySelector('ui-stepper, app-spec-choice')).toBeNull();
    expect(text(card?.querySelector('ui-tag'))).toBe('套組');
    expect(text(card?.querySelector('.price'))).toBe('一套 NT$2,640 · ¥12,000');
    expect(text(card?.querySelector('[data-testid="opened"]'))).toBe(
      '已開 2 套，還有 24 個可以認領',
    );
  });

  it('says nobody has opened one yet', async () => {
    const none = create(ProductSchema, {
      id: 'box',
      specs: box.specs,
      bundle: { maxBundles: 4, priceTotal: 2640n },
    });
    const t = await setup(ShopPageComponent, { products: [none] });
    expect(text(t.el.querySelector('[data-testid="opened"]'))).toBe('還沒有人開套');
  });

  it("shows a VIP the bundle's VIP price", async () => {
    const gb = groupBuy();
    gb.viewerIsVip = true;
    const t = await setup(ShopPageComponent, { gb, products: [box] });
    expect(text(t.el.querySelector('app-price-label'))).toBe('VIP 價 一套 NT$2,400 · ¥12,000');
  });

  it('has no stepper on its own page, only what one costs and how many are open', async () => {
    const t = await setup(ProductPageComponent, { products: [box], productId: 'box' });
    expect(t.el.querySelector('ui-stepper, app-spec-choice')).toBeNull();
    expect(text(t.el.querySelector('.price'))).toBe('一套 NT$2,640 · ¥12,000');
    expect(text(t.el.querySelector('[data-testid="bundle-note"]'))).toBe('最多 4 套，已開 2 套');
    expect(t.el.textContent).toContain('套組');
    expect(t.el.textContent).not.toContain('種規格');
    expect(t.el.textContent).not.toContain('這項商品已選');
  });

  it('says on the group-buy page how many pieces the member claimed', async () => {
    const claim = (id: string, specId: string, o: Record<string, unknown> = {}) => ({
      id,
      specId,
      productId: 'box',
      bundleId: 'b1',
      bundleNumber: 1,
      quantity: 1,
      status: OrderItemStatus.UNORDERED,
      ...o,
    });
    const order = create(OrderSchema, {
      id: 'o1',
      groupBuyId: 'g1',
      items: [
        claim('i1', 'a', { quantity: 2 }),
        claim('i2', 'b', { bundleId: 'b2', bundleNumber: 2 }),
        claim('i3', 'b', { bundleFallback: true }),
      ],
    });
    const t = await setup(ShopPageComponent, { products: [box], order, signedIn: true });
    const card = t.el.querySelector('[data-testid="product-box"]');
    expect(text(card?.querySelector('ui-tag.picked'))).toBe('你認領了 3 個');
    // The class the stylesheet places a bundle's tag and its price line by.
    expect(card?.classList.contains('bundle')).toBe(true);

    // A claim waiting in the cart counts while the group buy is open.
    TestBed.inject(GroupBuyCart).setClaim('a', 'b2', 1);
    await t.settle();
    expect(text(card?.querySelector('ui-tag.picked'))).toBe('你認領了 4 個');
  });

  it('counts the claims of the order, not of the cart, once the group buy is closed', async () => {
    const order = create(OrderSchema, {
      id: 'o1',
      groupBuyId: 'g1',
      items: [
        {
          id: 'i1',
          specId: 'a',
          productId: 'box',
          bundleId: 'b1',
          bundleNumber: 1,
          quantity: 2,
          status: OrderItemStatus.UNORDERED,
        },
      ],
    });
    const t = await setup(ShopPageComponent, {
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      products: [box],
      order,
      signedIn: true,
    });
    TestBed.inject(GroupBuyCart).setClaim('a', 'b2', 1);
    await t.settle();
    const card = t.el.querySelector('[data-testid="product-box"]');
    expect(text(card?.querySelector('ui-tag.picked'))).toBe('你認領了 2 個');
  });

  it('has no such tag on a bundle the member claimed nothing of', async () => {
    const t = await setup(ShopPageComponent, { products: [box] });
    expect(t.el.querySelector('[data-testid="product-box"] ui-tag.picked')).toBeNull();
  });

  it('writes the bundle tag and its note with no dot between them', async () => {
    const t = await setup(ProductPageComponent, { products: [box], productId: 'box' });
    const note = t.el.querySelector('[data-testid="bundle-note"]');
    expect(note?.previousElementSibling?.matches('ui-tag')).toBe(true);
    expect(note?.previousSibling?.textContent ?? '').not.toContain('·');
  });
});
