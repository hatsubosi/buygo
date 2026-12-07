import { create } from '@bufbuild/protobuf';
import { TestBed } from '@angular/core/testing';
import { GroupBuyService } from './groupbuy.service';
import { TransportToken } from '../providers/transport.token';
import {
  GroupBuySchema,
  ProductSchema,
  RoundingConfigSchema,
} from '../api/gen/buygo/v1/groupbuy_pb';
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

  describe('GroupBuy API Calls', () => {
    it('should load all group buys and update signal', async () => {
      const clientSpy = vi.spyOn(getClient(), 'listGroupBuys').mockResolvedValueOnce({
        groupBuys: [create(GroupBuySchema, { id: 'g1', title: 'G1' })],
        nextPageToken: '',
      });

      await service.loadGroupBuys();

      expect(clientSpy).toHaveBeenCalledTimes(1);
      expect(service.groupBuys().map((g) => g.id)).toEqual(['g1']);
      expect(service.isLoadingList()).toBe(false);
    });

    it('should set listError on load failure', async () => {
      vi.spyOn(getClient(), 'listGroupBuys').mockRejectedValue(new Error('network'));

      await service.loadGroupBuys();

      expect(service.listError()).toBe('network');
      expect(service.isLoadingList()).toBe(false);
    });

    it('should load group buy detail and update signals', async () => {
      const mockGB = create(GroupBuySchema, { id: 'g1', title: 'GB' });
      vi.spyOn(getClient(), 'getGroupBuy').mockResolvedValue({
        groupBuy: mockGB,
        products: [],
      });

      await service.loadGroupBuy('g1');

      expect(service.currentGroupBuy()?.id).toBe('g1');
      expect(service.isLoadingDetail()).toBe(false);
    });

    it('should load all manager projects pages', async () => {
      const clientSpy = vi
        .spyOn(getClient(), 'listManagerGroupBuys')
        .mockResolvedValueOnce({
          groupBuys: [create(GroupBuySchema, { id: 'g1', title: 'G1' })],
          nextPageToken: '100',
        })
        .mockResolvedValueOnce({
          groupBuys: [create(GroupBuySchema, { id: 'g2', title: 'G2' })],
          nextPageToken: '',
        });

      await service.loadManagerProjects();

      expect(clientSpy).toHaveBeenCalledTimes(2);
      expect(service.managerGroupBuys().map((g) => g.id)).toEqual(['g1', 'g2']);
    });

    it('should create group buy and update groupBuys signal', async () => {
      const mockGB = create(GroupBuySchema, { id: 'gb1', title: 'New GB' });
      const clientSpy = vi
        .spyOn(getClient(), 'createGroupBuy')
        .mockResolvedValue({ groupBuy: mockGB });

      const result = await service.createGroupBuy(
        'New GB',
        'Desc',
        [],
        'img.jpg',
        undefined,
        [],
        [],
        '5',
        create(RoundingConfigSchema, { method: 1, digit: 0 }),
        'USD',
      );

      expect(clientSpy).toHaveBeenCalledTimes(1);
      expect(result?.id).toBe('gb1');
      expect(service.groupBuys().some((g) => g.id === 'gb1')).toBe(true);
      expect(service.isActionLoading()).toBe(false);
    });

    it('should set actionError when createGroupBuy fails', async () => {
      vi.spyOn(getClient(), 'createGroupBuy').mockRejectedValue(new Error('fail'));

      const result = await service.createGroupBuy(
        't',
        'd',
        [],
        '',
        undefined,
        [],
        [],
        '1',
        undefined,
        'JPY',
      );

      expect(result).toBeNull();
      expect(service.actionError()).toBe('fail');
    });

    it('should update group buy and refresh groupBuys signal', async () => {
      const mockGB = create(GroupBuySchema, { id: 'gb1', title: 'Updated' });
      service.groupBuys.set([create(GroupBuySchema, { id: 'gb1', title: 'Old' })]);
      vi.spyOn(getClient(), 'updateGroupBuy').mockResolvedValue({ groupBuy: mockGB });

      await service.updateGroupBuy('gb1', 'Updated', 'desc', 2, [], 'cover', undefined, []);

      expect(service.groupBuys()[0].title).toBe('Updated');
    });

    it('should add product and update currentProducts signal', async () => {
      const mockProduct = create(ProductSchema, { id: 'p1', name: 'Prod' });
      vi.spyOn(getClient(), 'addProduct').mockResolvedValue({ product: mockProduct });

      await service.addProduct('gb1', 'Prod', '100', '0.23', ['L']);

      expect(service.currentProducts().some((p) => p.id === 'p1')).toBe(true);
    });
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
