import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { ItemVisibility } from '../../../core/api/gen/buygo/v1/common_pb';
import { UiChoice } from '../../../shared/ui/choice/choice';

/** Who can see a new group buy or event: everyone, the same as the stored default (GB-25, EV-07). */
export function itemVisibility() {
  return new FormControl<ItemVisibility>(ItemVisibility.EVERYONE, { nonNullable: true });
}

/** The stored value as the form holds it; an unset one is everyone. */
export function storedItemVisibility(stored: ItemVisibility | undefined): ItemVisibility {
  return stored === ItemVisibility.SIGNED_IN ? ItemVisibility.SIGNED_IN : ItemVisibility.EVERYONE;
}

/**
 * 誰看得到 of a settings page (GB-25, EV-07), shared by group buys and
 * events: two radios, 所有人 (listed on the home page, readable without
 * signing in) or 登入的人 (never listed, readable by a signed-in person who
 * has the link). The page puts it in the card with the status.
 */
@Component({
  selector: 'app-visibility-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiChoice],
  template: `
    <fieldset>
      <legend>誰看得到</legend>
      <ui-choice
        ><input
          type="radio"
          [formControl]="control()"
          [value]="Visibility.EVERYONE"
        />所有人（會出現在首頁）</ui-choice
      >
      <ui-choice
        ><input
          type="radio"
          [formControl]="control()"
          [value]="Visibility.SIGNED_IN"
        />登入的人（要有連結，不在首頁）</ui-choice
      >
    </fieldset>
  `,
  styles: `
    fieldset {
      display: flex;
      flex-direction: column;
      gap: 2px;
      margin: 0;
      padding: 8px 14px 12px;
      border: 1px solid var(--line);
      border-radius: 12px;
    }
    legend {
      padding: 0 6px;
      color: var(--text-muted);
      font-size: 12px;
    }
  `,
})
export class VisibilityBlockComponent {
  readonly control = input.required<FormControl<ItemVisibility>>();

  protected readonly Visibility = ItemVisibility;
}
