import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  contentChild,
  Directive,
  effect,
  input,
  signal,
  ViewEncapsulation,
} from '@angular/core';

let nextFieldId = 0;

/**
 * Text input, textarea or native select with the shared look. Use it inside
 * `<ui-field>`, which links the label, hint and error to it.
 */
@Directive({
  selector: 'input[uiInput], select[uiInput], textarea[uiInput]',
  host: {
    class: 'ui-input',
    '[attr.aria-invalid]': 'invalid() ? "true" : null',
    '[attr.aria-describedby]': 'describedBy()',
  },
})
export class UiInput {
  /** Set by the enclosing ui-field. */
  readonly invalid = signal(false);
  readonly describedBy = signal<string | null>(null);
}

/**
 * Label above, control, then one line under it: the error when there is one,
 * otherwise the hint (frontend.md「輸入、選擇…」). Optional fields get
 * 「（選填）」 after the label; required fields get no mark. A row that sets
 * `--ui-field-name-wrap: nowrap` keeps the label on one line.
 */
@Component({
  selector: 'ui-field',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  host: { class: 'ui-field' },
  template: `
    <label class="ui-field__label">
      <span class="ui-field__name">{{ name() }}</span>
      <ng-content />
    </label>
    @if (error()) {
      <span class="ui-field__error" [id]="messageId">{{ error() }}</span>
    } @else if (hint()) {
      <span class="ui-field__hint" [id]="messageId">{{ hint() }}</span>
    }
  `,
  styleUrl: './field.css',
})
export class UiField {
  readonly label = input.required<string>();
  readonly hint = input('');
  readonly error = input('');
  readonly optional = input(false, { transform: booleanAttribute });

  /** 「說明（選填）」; a label that ends with its own brackets keeps one pair: 「…（只算獲利用，選填）」. */
  protected readonly name = computed(() => {
    const label = this.label();
    if (!this.optional()) return label;
    return label.endsWith('）') ? `${label.slice(0, -1)}，選填）` : `${label}（選填）`;
  });
  protected readonly messageId = `ui-field-msg-${nextFieldId++}`;
  private readonly control = contentChild(UiInput);
  private readonly hasMessage = computed(() => !!(this.error() || this.hint()));

  constructor() {
    effect(() => {
      const control = this.control();
      if (!control) return;
      control.invalid.set(!!this.error());
      control.describedBy.set(this.hasMessage() ? this.messageId : null);
    });
  }
}
