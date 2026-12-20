import { ChangeDetectionStrategy, Component, booleanAttribute, input, output } from '@angular/core';
import { UiStepper } from '../../shared/ui/stepper/stepper';
import { UiTag } from '../../shared/ui/tag/tag';
import type { Tag } from '../groupbuy/my-order';
import type { ItemLine } from './event-page';

/**
 * An event's items as rows of one list: name, price and capacity, and at the
 * right the seats chosen: a stepper, or for an item of one seat (RG-02) a
 * checkbox that takes clicks anywhere on its row. A chosen row lights up. A
 * full item nobody here holds has the 已額滿 stamp where the control would be
 * (RG-03). Shared by the member's event page and the managers' registration
 * dialog. Seats already arrived show as 「已到 n」 and are the floor.
 */
@Component({
  selector: 'app-items-picker',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiStepper, UiTag],
  templateUrl: './items-picker.html',
  styleUrl: './items-picker.css',
})
export class ItemsPickerComponent {
  readonly lines = input.required<readonly ItemLine[]>();
  readonly seats = input.required<ReadonlyMap<string, number>>();
  /** False: the seats held are shown as 「×n」, nothing can change. */
  readonly editing = input(false);
  /** The list draws its own frame: for where no sheet around it does. */
  readonly framed = input(false, { transform: booleanAttribute });
  readonly seatsChange = output<{ id: string; quantity: number }>();

  /** The tags under the name; 已額滿 is the stamp at the right when nothing can be chosen. */
  protected tagsOf(line: ItemLine): readonly Tag[] {
    return line.full ? line.tags.filter((t) => t.label !== '已額滿') : line.tags;
  }

  protected toggle(id: string, event: globalThis.Event): void {
    this.seatsChange.emit({ id, quantity: (event.target as HTMLInputElement).checked ? 1 : 0 });
  }
}
