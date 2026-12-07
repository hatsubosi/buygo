import { TestBed } from '@angular/core/testing';
import { ToastService } from './toast.service';
import { UiToastService } from '../../ui/toast/toast.service';

describe('ToastService (legacy)', () => {
  let service: ToastService;
  let toasts: UiToastService;

  beforeEach(() => {
    TestBed.configureTestingModule({});
    service = TestBed.inject(ToastService);
    toasts = TestBed.inject(UiToastService);
  });

  it('forwards success and info as a normal toast', () => {
    service.show('已儲存', 'success');
    expect(toasts.current()).toMatchObject({ kind: 'normal', message: '已儲存' });
    service.show('Info msg');
    expect(toasts.current()).toMatchObject({ kind: 'normal', message: 'Info msg' });
  });

  it('forwards error as an error toast', () => {
    service.show('連不上伺服器', 'error');
    expect(toasts.current()).toMatchObject({ kind: 'error', message: '連不上伺服器' });
  });
});
