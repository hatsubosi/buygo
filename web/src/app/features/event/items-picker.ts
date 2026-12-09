import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { UiChoice } from '../../shared/ui/choice/choice';
import { UiStepper } from '../../shared/ui/stepper/stepper';
import { UiTag } from '../../shared/ui/tag/tag';
import type { ItemLine } from './event-page';

/**
 * An event's items with their price, capacity and tags, and the seats
 * chosen: a stepper, or a checkbox for an item of one seat (RG-02). Shared
 * by the member's event page (5-7) and the managers' registration dialog
 * (5-9). Seats already arrived show as 「已到 n」 and are the floor.
 */
@Component({
  selector: 'app-items-picker',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiChoice, UiStepper, UiTag],
  templateUrl: './items-picker.html',
  styleUrl: './items-picker.css',
})
export class ItemsPickerComponent {
  readonly lines = input.required<readonly ItemLine[]>();
  readonly seats = input.required<ReadonlyMap<string, number>>();
  /** False: the seats held are shown as 「×n」, nothing can change. */
  readonly editing = input(false);
  readonly seatsChange = output<{ id: string; quantity: number }>();

  protected toggle(id: string, event: globalThis.Event): void {
    this.seatsChange.emit({ id, quantity: (event.target as HTMLInputElement).checked ? 1 : 0 });
  }
}
