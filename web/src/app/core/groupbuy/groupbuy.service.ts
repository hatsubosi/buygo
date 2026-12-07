import { Injectable, inject } from '@angular/core';
import { createClient, type Transport } from '@connectrpc/connect';

import { RoundingConfig } from '../api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService as ProjectServiceDef } from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';

/**
 * Wrappers for the category and price template RPCs. The group buy wrappers
 * were removed in work item 2-3, which replaced those RPCs; they come back
 * with the pages that use them (from work item 2-10).
 */
@Injectable({ providedIn: 'root' })
export class GroupBuyService {
  private transport = inject(TransportToken) as Transport;
  private client = createClient(ProjectServiceDef, this.transport);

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
    exchangeRate: string,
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
    exchangeRate?: string,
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
