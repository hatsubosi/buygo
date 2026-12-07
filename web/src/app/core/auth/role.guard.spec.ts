import { TestBed } from '@angular/core/testing';
import { Router, ActivatedRouteSnapshot, RouterStateSnapshot } from '@angular/router';
import { adminGuard, managerGuard } from './role.guard';
import { AuthService } from './auth.service';
import { UserRole } from '../api/gen/buygo/v1/user_pb';

describe('managerGuard', () => {
  let mockAuthService: { user: ReturnType<typeof vi.fn> };
  let mockRouter: { createUrlTree: ReturnType<typeof vi.fn> };

  beforeEach(() => {
    mockAuthService = { user: vi.fn() };
    mockRouter = { createUrlTree: vi.fn().mockReturnValue('home-url-tree') };

    TestBed.configureTestingModule({
      providers: [
        { provide: AuthService, useValue: mockAuthService },
        { provide: Router, useValue: mockRouter },
      ],
    });
  });

  it('should allow access for Creator role', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.ORGANIZER });

    const result = TestBed.runInInjectionContext(() =>
      managerGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(result).toBe(true);
  });

  it('should allow access for SysAdmin role', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.SYSADMIN });

    const result = TestBed.runInInjectionContext(() =>
      managerGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(result).toBe(true);
  });

  it('should redirect User role to /', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.USER });

    const result = TestBed.runInInjectionContext(() =>
      managerGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(mockRouter.createUrlTree).toHaveBeenCalledWith(['/']);
    expect(result).toBe('home-url-tree');
  });

  it('should redirect when user is null', () => {
    mockAuthService.user.mockReturnValue(null);

    const result = TestBed.runInInjectionContext(() =>
      managerGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(mockRouter.createUrlTree).toHaveBeenCalledWith(['/']);
    expect(result).toBe('home-url-tree');
  });
});

describe('adminGuard', () => {
  let mockAuthService: { user: ReturnType<typeof vi.fn> };
  let mockRouter: { createUrlTree: ReturnType<typeof vi.fn> };

  beforeEach(() => {
    mockAuthService = { user: vi.fn() };
    mockRouter = { createUrlTree: vi.fn().mockReturnValue('home-url-tree') };

    TestBed.configureTestingModule({
      providers: [
        { provide: AuthService, useValue: mockAuthService },
        { provide: Router, useValue: mockRouter },
      ],
    });
  });

  it('should allow access for SysAdmin role', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.SYSADMIN });

    const result = TestBed.runInInjectionContext(() =>
      adminGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(result).toBe(true);
  });

  it('should redirect Creator role to /', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.ORGANIZER });

    const result = TestBed.runInInjectionContext(() =>
      adminGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(mockRouter.createUrlTree).toHaveBeenCalledWith(['/']);
    expect(result).toBe('home-url-tree');
  });

  it('should redirect User role to /', () => {
    mockAuthService.user.mockReturnValue({ role: UserRole.USER });

    const result = TestBed.runInInjectionContext(() =>
      adminGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(mockRouter.createUrlTree).toHaveBeenCalledWith(['/']);
    expect(result).toBe('home-url-tree');
  });

  it('should redirect when user is null', () => {
    mockAuthService.user.mockReturnValue(null);

    const result = TestBed.runInInjectionContext(() =>
      adminGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    );

    expect(mockRouter.createUrlTree).toHaveBeenCalledWith(['/']);
    expect(result).toBe('home-url-tree');
  });
});
