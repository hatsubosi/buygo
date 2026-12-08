import { Code, ConnectError } from '@connectrpc/connect';

/**
 * One sentence for a failed RPC, to show beside the operation that failed
 * (frontend.md「錯誤」). `byCode` gives specific sentences for codes the
 * screen understands; an unreachable server always gets the shared one.
 */
export function rpcErrorText(err: unknown, byCode: Partial<Record<Code, string>> = {}): string {
  if (err instanceof ConnectError) {
    if (err.code === Code.Unavailable || err.code === Code.Unknown) {
      return '連不上伺服器，請再試一次';
    }
    return byCode[err.code] ?? '操作失敗，請再試一次';
  }
  return '連不上伺服器，請再試一次';
}

/**
 * The server's own sentence when the code is one whose messages are written
 * for the person at the screen (A-1's FailedPrecondition checks, field
 * limits), otherwise rpcErrorText.
 */
export function rpcServerText(
  err: unknown,
  codes: readonly Code[],
  byCode: Partial<Record<Code, string>> = {},
): string {
  if (err instanceof ConnectError && codes.includes(err.code) && err.rawMessage) {
    return err.rawMessage;
  }
  return rpcErrorText(err, byCode);
}
