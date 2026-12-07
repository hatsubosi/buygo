import { TestBed } from '@angular/core/testing';
import { GroupBuyService } from './groupbuy.service';
import { TransportToken } from '../providers/transport.token';

describe('GroupBuyService', () => {
  let service: GroupBuyService;
  const mockTransport = {};

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [GroupBuyService, { provide: TransportToken, useValue: mockTransport }],
    });
    service = TestBed.inject(GroupBuyService);
  });

  it('should be created', () => {
    expect(service).toBeTruthy();
  });
});
