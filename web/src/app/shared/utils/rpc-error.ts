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
 * The server's sentence without the kind of error Go puts before it
 * ("failed precondition: 至少要有一個項目才能開放").
 */
export function serverText(err: ConnectError): string {
  return err.rawMessage.replace(/^(?:[a-z][a-z ]*: )+/, '');
}

/** Whether the server answered that the thing is not there (or not yours to see). */
export function isNotFound(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.NotFound;
}

/**
 * The line under 「讀取失敗」: the server's reason when it wrote one for the
 * person at the screen, the shared sentence when the server cannot be
 * reached, otherwise nothing. Reasons for people are in Chinese; texts like
 * "internal error" are for programs.
 */
export function loadErrorReason(err: unknown): string {
  if (!(err instanceof ConnectError)) return rpcErrorText(err);
  if (err.code === Code.Unavailable || err.code === Code.Unknown) return rpcErrorText(err);
  const text = serverText(err);
  return /\p{Script=Han}/u.test(text) ? text : '';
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
    return serverText(err);
  }
  return rpcErrorText(err, byCode);
}
