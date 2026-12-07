import { Injector } from '@angular/core';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { describe, expect, it, vi } from 'vitest';
import { ErrorDetailSchema } from '../api/gen/buygo/v1/common_pb';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { AuthService } from './auth.service';
import { errorInterceptor } from './error.interceptor';

function setup() {
  const auth = {
    handleUnauthenticated: vi.fn(),
    handleSuspended: vi.fn(),
    refresh: vi.fn().mockResolvedValue(undefined),
  };
  const toast = { error: vi.fn() };
  const injector = Injector.create({
    providers: [
      { provide: AuthService, useValue: auth },
      { provide: UiToastService, useValue: toast },
    ],
  });
  const req = { header: new Headers(), url: 'http://test/api' };
  const call = (next: ReturnType<typeof vi.fn>) =>
    errorInterceptor(injector)(next as never)(req as never);
  return { auth, toast, call };
}

const suspended = () =>
  new ConnectError('account suspended', Code.PermissionDenied, undefined, [
    { desc: ErrorDetailSchema, value: create(ErrorDetailSchema, { reason: 'SUSPENDED' }) },
  ]);

describe('errorInterceptor', () => {
  it('passes successful responses through untouched', async () => {
    const { auth, toast, call } = setup();
    const res = { ok: true };
    expect(await call(vi.fn().mockResolvedValue(res))).toBe(res);
    expect(auth.handleUnauthenticated).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('hands Unauthenticated to the auth service and rethrows, with no other toast', async () => {
    const { auth, toast, call } = setup();
    const err = new ConnectError('no session', Code.Unauthenticated);
    await expect(call(vi.fn().mockRejectedValue(err))).rejects.toBe(err);
    expect(auth.handleUnauthenticated).toHaveBeenCalledTimes(1);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('hands a SUSPENDED refusal to the auth service, with no toast', async () => {
    const { auth, toast, call } = setup();
    const err = suspended();
    await expect(call(vi.fn().mockRejectedValue(err))).rejects.toBe(err);
    expect(auth.handleSuspended).toHaveBeenCalledTimes(1);
    expect(auth.handleUnauthenticated).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('asks GetMe again after another PermissionDenied (the role may have changed), no toast', async () => {
    const { auth, toast, call } = setup();
    const err = new ConnectError('nope', Code.PermissionDenied);
    await expect(call(vi.fn().mockRejectedValue(err))).rejects.toBe(err);
    expect(auth.handleSuspended).not.toHaveBeenCalled();
    expect(auth.refresh).toHaveBeenCalledTimes(1);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('leaves other errors to the page that made the call: no toast', async () => {
    const { auth, toast, call } = setup();
    for (const code of [Code.Internal, Code.NotFound, Code.Unavailable, Code.InvalidArgument]) {
      const err = new ConnectError('boom', code);
      await expect(call(vi.fn().mockRejectedValue(err))).rejects.toBe(err);
    }
    expect(toast.error).not.toHaveBeenCalled();
    expect(auth.refresh).not.toHaveBeenCalled();
  });

  it('rethrows non-Connect errors without handling them', async () => {
    const { auth, toast, call } = setup();
    const err = new Error('plain');
    await expect(call(vi.fn().mockRejectedValue(err))).rejects.toBe(err);
    expect(auth.handleUnauthenticated).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });
});
