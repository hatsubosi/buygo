import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormGroup, ReactiveFormsModule } from '@angular/forms';

import { UiField, UiInput } from '../field/field';

export type UiContactField = 'platform' | 'handle' | 'note';

/**
 * How the organizer reaches the member: the platform and the ID side by
 * side, an optional note, and one line saying who sees them. The form is the
 * page's: `group` holds the controls `platform` (0 for none chosen),
 * `handle` and, with `withNote`, `note`. Errors come from the page, which
 * decides when they show; `left` says a field was left. Each control carries
 * `data-field` so the page can focus the first one in error.
 */
@Component({
  selector: 'ui-contact-fields',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiField, UiInput],
  template: `
    <ng-container [formGroup]="group()">
      <div class="pair">
        <ui-field label="聯絡方式" [error]="errorOf()('platform')">
          <select
            uiInput
            formControlName="platform"
            data-field="platform"
            (blur)="left.emit('platform')"
          >
            <option [ngValue]="0">請選擇</option>
            @for (p of platforms(); track p.value) {
              <option [ngValue]="p.value">{{ p.label }}</option>
            }
          </select>
        </ui-field>
        <ui-field label="ID" [error]="errorOf()('handle')">
          <input
            uiInput
            type="text"
            formControlName="handle"
            data-field="handle"
            autocomplete="off"
            (blur)="left.emit('handle')"
          />
        </ui-field>
      </div>
      @if (withNote()) {
        <ui-field label="備註" optional [error]="errorOf()('note')">
          <textarea
            uiInput
            rows="2"
            formControlName="note"
            data-field="note"
            (blur)="left.emit('note')"
          ></textarea>
        </ui-field>
      }
      @if (hint(); as text) {
        <p class="hint">{{ text }}</p>
      }
    </ng-container>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }
    .pair {
      display: grid;
      grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
      gap: 10px;
    }
    .hint {
      margin: 0;
      color: var(--text-muted);
      font-size: 13px;
    }
    @media (min-width: 768px) {
      .pair {
        grid-template-columns: 200px minmax(0, 1fr);
        gap: 16px;
        max-width: 560px;
      }
    }
  `,
})
export class UiContactFields {
  /** A form holding `platform`, `handle` and (with `withNote`) `note`; it may hold more. */
  readonly group = input.required<FormGroup>();
  readonly platforms = input.required<readonly { value: number; label: string }[]>();
  /** The error to show under a field; empty for none. */
  readonly errorOf = input.required<(field: UiContactField) => string>();
  /** Who sees these and what happens to them next time. */
  readonly hint = input('');
  readonly withNote = input(true);
  readonly left = output<UiContactField>();
}
