import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';

import { ErrorDetailSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import { CHANGED, ChangeFlow, UNKNOWN } from './change-flow';

export const conflict = (bundles: { bundleId: string; ownerName?: string }[] = []) =>
  new ConnectError('changed', Code.FailedPrecondition, undefined, [
    { desc: ErrorDetailSchema, value: { reason: 'CONFLICT', bundles } },
  ]);

/** A flow whose n-th read gives n. */
function flow(o: { done?: (n: number) => boolean; notFound?: boolean } = {}) {
  let n = 0;
  const read = vi.fn(async () => ++n);
  return {
    read,
    flow: new ChangeFlow<number>({ read, done: o.done, notFoundIsChange: o.notFound }),
  };
}

describe('ChangeFlow', () => {
  it('ignores a read that answers after clear()', async () => {
    let answer: (n: number) => void = () => undefined;
    const f = new ChangeFlow<number>({
      read: () => new Promise<number>((done) => (answer = done)),
    });
    const loading = f.load();
    f.clear();
    expect(f.reading()).toBe(false);
    answer(1);
    await loading;
    expect(f.drawn()).toBeNull();
    expect(f.ready()).toBe(false);
  });

  it('sends what is drawn, once', async () => {
    const { flow: f } = flow();
    await f.load();
    const request = vi.fn(async () => undefined);
    expect(await f.send(request)).toBe(true);
    expect(request.mock.calls).toEqual([[1]]);
  });

  it('after a CONFLICT reads again and waits for another press', async () => {
    const { flow: f, read } = flow();
    await f.load();
    const request = vi.fn(async () => {
      throw conflict([{ bundleId: 'bd1', ownerName: '阿哲' }]);
    });
    expect(await f.send(request)).toBe(false);
    expect(request).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledTimes(2);
    expect(f.drawn()).toBe(2);
    expect(f.notice()).toBe(CHANGED);
    expect(f.conflicts().map((b) => b.ownerName)).toEqual(['阿哲']);
    expect(f.ready()).toBe(true);
  });

  it('keeps the confirm off when the read after a CONFLICT fails', async () => {
    const { flow: f, read } = flow();
    await f.load();
    read.mockRejectedValueOnce(new ConnectError('', Code.Unavailable));
    await f.send(async () => {
      throw conflict();
    });
    expect(f.drawn()).toBeNull();
    expect(f.ready()).toBe(false);
    expect(f.readError()).not.toBe('');
    const request = vi.fn(async () => undefined);
    expect(await f.send(request)).toBe(false);
    expect(request).not.toHaveBeenCalled();
  });

  it('treats NotFound as a change only where asked', async () => {
    const notFound = async () => {
      throw new ConnectError('gone', Code.NotFound);
    };
    const move = flow({ notFound: true });
    await move.flow.load();
    await move.flow.send(notFound);
    expect(move.flow.notice()).toBe(CHANGED);
    const other = flow();
    await other.flow.load();
    await other.flow.send(notFound);
    expect(other.flow.notice()).toBe('');
    expect(other.flow.error()).not.toBe('');
    expect(other.read).toHaveBeenCalledTimes(1);
  });

  it('after a lost answer reads before anything is offered again', async () => {
    const { flow: f, read } = flow({ done: () => false });
    await f.load();
    const request = vi.fn(async () => {
      throw new ConnectError('', Code.DeadlineExceeded);
    });
    expect(await f.send(request)).toBe(false);
    expect(request).toHaveBeenCalledTimes(1);
    expect(read).toHaveBeenCalledTimes(2);
    expect(f.notice()).toBe(UNKNOWN);
  });

  it('closes after a lost answer when the fresh read shows the change', async () => {
    const { flow: f } = flow({ done: (n) => n === 2 });
    await f.load();
    expect(
      await f.send(async () => {
        throw new ConnectError('', Code.Unknown);
      }),
    ).toBe(true);
  });

  it('drops a read that answers after a newer one', async () => {
    let finish: (n: number) => void = () => undefined;
    const read = vi
      .fn<() => Promise<number>>()
      .mockImplementationOnce(() => new Promise((r) => (finish = r)))
      .mockResolvedValueOnce(2);
    const f = new ChangeFlow<number>({ read });
    const first = f.load();
    await f.load();
    finish(1);
    await first;
    expect(f.drawn()).toBe(2);
  });
});
