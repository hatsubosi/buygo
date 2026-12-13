import { Code, ConnectError } from '@connectrpc/connect';
import { loadErrorReason, rpcErrorText, rpcServerText, serverText } from './rpc-error';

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

  it('gives a failed read the reason written for people, and no other', () => {
    expect(loadErrorReason(new ConnectError('只有主辦人可以看', Code.PermissionDenied))).toBe(
      '只有主辦人可以看',
    );
    expect(loadErrorReason(new ConnectError('internal error', Code.Internal))).toBe('');
    const unreachable = '連不上伺服器，請再試一次';
    expect(loadErrorReason(new ConnectError('HTTP 502', Code.Unavailable))).toBe(unreachable);
    expect(loadErrorReason(new TypeError('fetch failed'))).toBe(unreachable);
  });

  it('drops the kind of error before the sentence', () => {
    const text = '至少要有一個項目才能開放';
    const err = new ConnectError(`failed precondition: ${text}`, Code.FailedPrecondition);
    expect(rpcServerText(err, [Code.FailedPrecondition])).toBe(text);
    expect(loadErrorReason(err)).toBe(text);
    expect(serverText(new ConnectError('A4: 太大', Code.InvalidArgument))).toBe('A4: 太大');
  });
});
