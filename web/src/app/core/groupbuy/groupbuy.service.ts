import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Injectable, inject, signal } from '@angular/core';
import { createClient, type Transport } from '@connectrpc/connect';

import {
  GroupBuy,
  Product,
  ShippingConfig,
  RoundingConfig,
  RoundingMethod,
  RoundingConfigSchema,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService as ProjectServiceDef } from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';
import { paginateAll } from '../utils/paginate-all';

@Injectable({ providedIn: 'root' })
export class GroupBuyService {
  private transport = inject(TransportToken) as Transport;
  private client = createClient(ProjectServiceDef, this.transport);

  // ── GroupBuy list ──────────────────────────────────────────────
  readonly groupBuys = signal<GroupBuy[]>([]);
  readonly isLoadingList = signal(false);
  readonly listError = signal<string | null>(null);

  // ── GroupBuy detail ────────────────────────────────────────────
  readonly currentGroupBuy = signal<GroupBuy | null>(null);
  readonly currentProducts = signal<Product[]>([]);
  readonly isLoadingDetail = signal(false);
  readonly detailError = signal<string | null>(null);

  // ── Manager view ───────────────────────────────────────────────
  readonly managerGroupBuys = signal<GroupBuy[]>([]);

  // ── Action state (create/update GB) ───────────────────────────
  readonly isActionLoading = signal(false);
  readonly actionError = signal<string | null>(null);

  private static getErrorMessage(error: unknown, fallback: string): string {
    if (error instanceof Error && error.message) {
      return error.message;
    }
    return fallback;
  }

  // ────────────────────────────────────────────────────────────────
  // GroupBuy CRUD
  // ────────────────────────────────────────────────────────────────

  async loadGroupBuys(): Promise<void> {
    this.isLoadingList.set(true);
    this.listError.set(null);
    try {
      const all = await paginateAll(
        (pageToken) => this.client.listGroupBuys({ pageSize: 100, pageToken }),
        (res) => res.groupBuys,
      );
      this.groupBuys.set(all);
    } catch (err: unknown) {
      this.listError.set(GroupBuyService.getErrorMessage(err, 'Failed to load group buys'));
    } finally {
      this.isLoadingList.set(false);
    }
  }

  async loadGroupBuy(id: string): Promise<void> {
    this.isLoadingDetail.set(true);
    this.detailError.set(null);
    this.currentProducts.set([]);
    try {
      const res = await this.client.getGroupBuy({ groupBuyId: id });
      if (!res.groupBuy) throw new Error('Project not found');
      this.currentGroupBuy.set(res.groupBuy);
      this.currentProducts.set(res.products);
    } catch (err: unknown) {
      this.detailError.set(GroupBuyService.getErrorMessage(err, 'Failed to load group buy'));
    } finally {
      this.isLoadingDetail.set(false);
    }
  }

  async loadManagerProjects(): Promise<void> {
    const all = await paginateAll(
      (pageToken) => this.client.listManagerGroupBuys({ pageSize: 100, pageToken }),
      (res) => res.groupBuys,
    );
    this.managerGroupBuys.set(all);
  }

  async createGroupBuy(
    title: string,
    description: string,
    products: Product[],
    coverImage: string,
    deadline: Date | undefined,
    shippingConfigs: ShippingConfig[],
    managerIds: string[],
    exchangeRate: number,
    roundingConfig: RoundingConfig | undefined,
    sourceCurrency: string,
  ): Promise<GroupBuy | null> {
    this.isActionLoading.set(true);
    this.actionError.set(null);
    try {
      const res = await this.client.createGroupBuy({
        title,
        description,
        products,
        coverImageUrl: coverImage,
        deadline: deadline ? timestampFromDate(deadline) : undefined,
        shippingConfigs,
        managerIds,
        exchangeRate,
        roundingConfig,
        sourceCurrency,
      });
      const groupBuy = res.groupBuy;
      if (!groupBuy) throw new Error('No project returned');
      this.groupBuys.update((prev) => [...prev, groupBuy]);
      return groupBuy;
    } catch (err: unknown) {
      this.actionError.set(GroupBuyService.getErrorMessage(err, 'Failed to create group buy'));
      return null;
    } finally {
      this.isActionLoading.set(false);
    }
  }

  async updateGroupBuy(
    id: string,
    title: string,
    description: string,
    status: number,
    products: Product[],
    coverImage: string,
    deadline: Date | undefined,
    shippingConfigs: ShippingConfig[],
    managerIds?: string[],
    exchangeRate?: number,
    roundingConfig?: RoundingConfig,
    sourceCurrency?: string,
  ): Promise<GroupBuy | null> {
    this.isActionLoading.set(true);
    this.actionError.set(null);
    try {
      const res = await this.client.updateGroupBuy({
        groupBuyId: id,
        title,
        description,
        status,
        products,
        coverImageUrl: coverImage,
        deadline: deadline ? timestampFromDate(deadline) : undefined,
        shippingConfigs,
        managerIds,
        exchangeRate,
        roundingConfig,
        sourceCurrency,
      });
      const groupBuy = res.groupBuy;
      if (!groupBuy) throw new Error('No project returned');
      this.groupBuys.update((prev) => prev.map((gb) => (gb.id === id ? groupBuy : gb)));
      if (this.currentGroupBuy()?.id === id) {
        this.currentGroupBuy.set(groupBuy);
      }
      return groupBuy;
    } catch (err: unknown) {
      this.actionError.set(GroupBuyService.getErrorMessage(err, 'Failed to update group buy'));
      return null;
    } finally {
      this.isActionLoading.set(false);
    }
  }

  // ────────────────────────────────────────────────────────────────
  // Products
  // ────────────────────────────────────────────────────────────────

  async addProduct(
    groupBuyId: string,
    name: string,
    priceOriginal: number,
    exchangeRate: number,
    specs: string[],
  ): Promise<void> {
    this.isActionLoading.set(true);
    this.actionError.set(null);
    try {
      const res = await this.client.addProduct({
        groupBuyId,
        name,
        priceOriginal: BigInt(priceOriginal),
        exchangeRate,
        specs,
        roundingConfig: create(RoundingConfigSchema, { method: RoundingMethod.CEIL, digit: 100 }),
      });
      const product = res.product;
      if (!product) throw new Error('No product returned');
      this.currentProducts.update((prev) => [...prev, product]);
    } catch (err: unknown) {
      this.actionError.set(GroupBuyService.getErrorMessage(err, 'Failed to add product'));
    } finally {
      this.isActionLoading.set(false);
    }
  }

  // ────────────────────────────────────────────────────────────────
  // Categories
  // ────────────────────────────────────────────────────────────────

  async createCategory(name: string, specNames: string[]) {
    return this.client.createCategory({ name, specNames });
  }

  async listCategories() {
    const res = await this.client.listCategories({});
    return res.categories;
  }

  // ────────────────────────────────────────────────────────────────
  // Price Templates
  // ────────────────────────────────────────────────────────────────

  async createPriceTemplate(
    name: string,
    sourceCurrency: string,
    exchangeRate: number,
    roundingConfig?: RoundingConfig,
  ) {
    const res = await this.client.createPriceTemplate({
      name,
      sourceCurrency,
      exchangeRate,
      roundingConfig,
    });
    return res.template;
  }

  async listPriceTemplates() {
    const res = await this.client.listPriceTemplates({});
    return res.templates;
  }

  async getPriceTemplate(templateId: string) {
    const res = await this.client.getPriceTemplate({ templateId });
    return res.template;
  }

  async updatePriceTemplate(
    templateId: string,
    name?: string,
    sourceCurrency?: string,
    exchangeRate?: number,
    roundingConfig?: RoundingConfig,
  ) {
    const res = await this.client.updatePriceTemplate({
      templateId,
      name,
      sourceCurrency,
      exchangeRate,
      roundingConfig,
    });
    return res.template;
  }

  async deletePriceTemplate(templateId: string) {
    return this.client.deletePriceTemplate({ templateId });
  }
}
