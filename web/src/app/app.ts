import { Component, ChangeDetectionStrategy } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { BusyLineComponent } from './core/layout/busy-line';
import { UiToastHost } from './shared/ui/toast/toast-host';

@Component({
  selector: 'app-root',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BusyLineComponent, RouterOutlet, UiToastHost],
  templateUrl: './app.html',
  styleUrl: './app.css',
})
export class App {}
