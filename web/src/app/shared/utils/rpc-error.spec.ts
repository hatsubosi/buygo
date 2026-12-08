import { Code, ConnectError } from '@connectrpc/connect';
import { rpcErrorText, rpcServerText } from './rpc-error';

describe('rpc-error', () => {
  it('gives the shared sentence for an unreachable server', () => {
    expect(rpcErrorText(new TypeError('fetch failed'))).toBe('連不上伺服器，請再試一次');
    expect(rpcErrorText(new ConnectError('x', Code.Unavailable))).toBe('連不上伺服器，請再試一次');
  });

  it('shows the server sentence only for the codes asked for', () => {
    const err = new ConnectError('有 3 張訂單選了宅配，不能拿掉', Code.FailedPrecondition);
    expect(rpcServerText(err, [Code.FailedPrecondition])).toBe('有 3 張訂單選了宅配，不能拿掉');
    expect(rpcServerText(err, [Code.InvalidArgument])).toBe('操作失敗，請再試一次');
    expect(
      rpcServerText(new ConnectError('', Code.NotFound), [Code.NotFound], {
        [Code.NotFound]: '找不到這位使用者',
      }),
    ).toBe('找不到這位使用者');
  });
});
