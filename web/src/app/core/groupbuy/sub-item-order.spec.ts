import { create } from '@bufbuild/protobuf';

import { ProductSchema } from '../api/gen/buygo/v1/groupbuy_pb';
import { inSubItemOrder } from './sub-item-order';

describe('inSubItemOrder', () => {
  const box = create(ProductSchema, { specs: [{ id: 'a' }, { id: 'b' }, { id: 'c' }] });
  const line = (id: string, specId: string, bundleId = '') => ({ id, specId, bundleId });

  it('sorts each bundle by the sub-items, keeping equal ones and other lines as they were', () => {
    const lines = [
      line('tea', 'x'),
      line('c1', 'c', 'b1'),
      line('f2', 'a', 'b1'),
      line('other', 'b', 'b2'),
      line('f1', 'a', 'b1'),
      line('cup', 'y'),
      line('b', 'b', 'b1'),
    ];
    expect(inSubItemOrder(lines, [box]).map((l) => l.id)).toEqual([
      'tea',
      'f2',
      'f1',
      'b',
      'c1',
      'other',
      'cup',
    ]);
  });
});
