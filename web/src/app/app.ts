import { ChangeDetectionStrategy, Component, DOCUMENT, effect, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { AuthService } from './core/auth/auth.service';
import { Busy } from './core/layout/busy';
import { BusyLineComponent } from './core/layout/busy-line';
import { UiToastHost } from './shared/ui/toast/toast-host';

@Component({
  selector: 'app-root',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BusyLineComponent, RouterOutlet, UiToastHost],
  templateUrl: './app.html',
  styleUrl: './app.css',
})
export class App {
  constructor() {
    const busy = inject(Busy);
    const auth = inject(AuthService);
    const boot = inject(DOCUMENT).getElementById('boot');
    // index.html's boot screen stays until there is a page to show in its
    // place: the first navigation is over and who is signed in is known.
    effect(() => {
      if (busy.arrived() && !auth.isLoading()) boot?.remove();
    });
  }
}
