import { describe, expect, it, vi } from 'vitest';
import { ConnectError, Code } from '@connectrpc/connect';
import { errorInterceptor } from './error.interceptor';
import { AuthService } from './auth.service';
import { Router } from '@angular/router';
import { UiToastService } from '../../shared/ui/toast/toast.service';

describe('errorInterceptor', () => {
  const createMocks = () => {
    const authService = { logout: vi.fn() } as any as AuthService;
    const router = {
      navigate: vi.fn(),
      url: '/current-page',
    } as any as Router;
    const toast = { error: vi.fn() } as any as UiToastService;
    const req = { header: new Headers(), url: 'http://test/api' };
    return { authService, router, toast, req };
  };

  it('should pass through successful requests', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const expectedResponse = { ok: true };
    const next = vi.fn().mockResolvedValue(expectedResponse);

    const result = await interceptor(next)(req as never);

    expect(result).toBe(expectedResponse);
    expect(authService.logout).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('should logout and redirect on Unauthenticated error', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('unauthenticated', Code.Unauthenticated);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(authService.logout).toHaveBeenCalled();
    expect(router.navigate).toHaveBeenCalledWith(['/login'], {
      queryParams: { returnUrl: '/current-page' },
    });
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('should show toast for NotFound error', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('not found', Code.NotFound);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(toast.error).toHaveBeenCalledWith('Resource not found');
    expect(authService.logout).not.toHaveBeenCalled();
  });

  it('should show toast for PermissionDenied error', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('denied', Code.PermissionDenied);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(toast.error).toHaveBeenCalledWith('Access denied');
  });

  it('should show toast for Internal error', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('internal', Code.Internal);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(toast.error).toHaveBeenCalledWith('Server error, please try again');
  });

  it('should show toast for Unavailable error', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('unavailable', Code.Unavailable);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(toast.error).toHaveBeenCalledWith('Service unavailable, please try again later');
  });

  it('should use error message as fallback for unmapped error codes', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new ConnectError('custom error message', Code.AlreadyExists);
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow(error);

    expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('custom error message'));
  });

  it('should rethrow non-ConnectError without toast or logout', async () => {
    const { authService, router, toast, req } = createMocks();
    const interceptor = errorInterceptor(authService, router, toast);
    const error = new Error('network failure');
    const next = vi.fn().mockRejectedValue(error);

    await expect(interceptor(next)(req as never)).rejects.toThrow('network failure');

    expect(authService.logout).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });
});
