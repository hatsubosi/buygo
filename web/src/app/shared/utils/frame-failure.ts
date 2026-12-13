/**
 * Why a management frame has nothing to name in its head: not read yet or read
 * (''), a read that failed, or a thing that is not there.
 */
export type FrameFailure = '' | 'failed' | 'missing';
