import { inject, Injectable } from '@angular/core';
import { UiToastService } from '../../ui/toast/toast.service';

/**
 * Old pages' toast API, kept so they keep working until they are redrawn.
 * It forwards to the new single toast (shared/ui/toast): 'error' becomes an
 * error toast, 'success' and 'info' a normal one. New code uses UiToastService.
 */
@Injectable({ providedIn: 'root' })
export class ToastService {
  private readonly toasts = inject(UiToastService);

  show(message: string, type: 'success' | 'error' | 'info' = 'info'): void {
    if (type === 'error') {
      this.toasts.error(message);
    } else {
      this.toasts.show(message);
    }
  }
}
