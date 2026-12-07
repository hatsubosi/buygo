import { Component, ChangeDetectionStrategy } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { UiToastHost } from './shared/ui/toast/toast-host';

@Component({
  selector: 'app-root',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, UiToastHost],
  templateUrl: './app.html',
  styleUrl: './app.css',
})
export class App {}
