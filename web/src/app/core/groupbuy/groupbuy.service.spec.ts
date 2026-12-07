import { TestBed } from '@angular/core/testing';
import { GroupBuyService } from './groupbuy.service';
import { TransportToken } from '../providers/transport.token';
import { vi } from 'vitest';

describe('GroupBuyService', () => {
  let service: GroupBuyService;
  type ClientLike = Record<string, (...args: any[]) => any>;
  const mockTransport = {};

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [GroupBuyService, { provide: TransportToken, useValue: mockTransport }],
    });
    service = TestBed.inject(GroupBuyService);
  });

  const getClient = (): ClientLike => (service as any as { client: ClientLike }).client;

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  describe('Client Wrappers', () => {
    it('should call category and template APIs', async () => {
      vi.spyOn(getClient(), 'createCategory').mockResolvedValue({
        category: { id: 'c1' },
      });
      vi.spyOn(getClient(), 'listCategories').mockResolvedValue({
        categories: [{ id: 'c1' }],
      });
      vi.spyOn(getClient(), 'createPriceTemplate').mockResolvedValue({
        template: { id: 't1' },
      });
      vi.spyOn(getClient(), 'listPriceTemplates').mockResolvedValue({
        templates: [{ id: 't1' }],
      });
      vi.spyOn(getClient(), 'getPriceTemplate').mockResolvedValue({
        template: { id: 't1' },
      });
      vi.spyOn(getClient(), 'updatePriceTemplate').mockResolvedValue({
        template: { id: 't1-updated' },
      });
      vi.spyOn(getClient(), 'deletePriceTemplate').mockResolvedValue({});

      await expect(service.createCategory('cat', ['size'])).resolves.toEqual({
        category: { id: 'c1' },
      });
      await expect(service.listCategories()).resolves.toEqual([{ id: 'c1' }]);
      await expect(service.createPriceTemplate('tpl', 'JPY', '0.23')).resolves.toEqual({
        id: 't1',
      });
      await expect(service.listPriceTemplates()).resolves.toEqual([{ id: 't1' }]);
      await expect(service.getPriceTemplate('t1')).resolves.toEqual({ id: 't1' });
      await expect(service.updatePriceTemplate('t1', 'name')).resolves.toEqual({
        id: 't1-updated',
      });
      await expect(service.deletePriceTemplate('t1')).resolves.toEqual({});
    });
  });
});
