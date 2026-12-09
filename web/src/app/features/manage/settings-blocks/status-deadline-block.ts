import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiSegmented, type UiSegment } from '../../../shared/ui/segmented/segmented';

export type StatusKey = 'draft' | 'open' | 'closed' | 'archived';

export const STATUS: Record<StatusKey, LifecycleStatus> = {
  draft: LifecycleStatus.DRAFT,
  open: LifecycleStatus.OPEN,
  closed: LifecycleStatus.CLOSED,
  archived: LifecycleStatus.ARCHIVED,
};

const STATUS_SEGMENTS: UiSegment<StatusKey>[] = [
  { value: 'draft', label: '草稿' },
  { value: 'open', label: '開放中' },
  { value: 'closed', label: '已截止' },
  { value: 'archived', label: '已封存' },
];

export function statusKey(status: LifecycleStatus | undefined): StatusKey {
  const found = (Object.keys(STATUS) as StatusKey[]).find((k) => STATUS[k] === status);
  return found ?? 'draft';
}

/**
 * The status buttons and the deadline field of a settings page, shared by
 * group buys and events (the card and its heading stay with the page;
 * fields projected with `before` go above the buttons, the rest below).
 * Archiving is the creator's (GB-09, EV-01): a manager sees 已封存 only
 * while it is archived, and then cannot change the status.
 */
@Component({
  selector: 'app-status-deadline',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiField, UiInput, UiSegmented],
  template: `
    <ng-content select="[before]" />
    @if (showStatus()) {
      <ui-segmented
        label="狀態"
        [stretch]="true"
        [options]="segments()"
        [value]="shown()"
        [disabled]="locked()"
        (valueChange)="pick.emit($event)"
      />
    }
    <ui-field [label]="deadlineLabel()" [hint]="deadlineHint()" [error]="deadlineError()">
      <input uiInput type="datetime-local" [formControl]="deadline()" />
    </ui-field>
    <ng-content />
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
  `,
})
export class StatusDeadlineBlockComponent {
  /** False on a new page: there is no status to change yet. */
  readonly showStatus = input(true);
  readonly isCreator = input(false);
  /** The stored status. */
  readonly current = input<StatusKey>('draft');
  /** The segment shown: the target while its confirm dialog is open. */
  readonly shown = input<StatusKey>('draft');
  readonly deadline = input.required<FormControl<string>>();
  readonly deadlineLabel = input.required<string>();
  readonly deadlineHint = input('');
  readonly deadlineError = input('');
  /** A segment was pressed; the page asks for confirmation. */
  readonly pick = output<StatusKey | undefined>();

  protected readonly segments = computed(() =>
    this.isCreator() || this.current() === 'archived'
      ? STATUS_SEGMENTS
      : STATUS_SEGMENTS.filter((s) => s.value !== 'archived'),
  );
  protected readonly locked = computed(() => !this.isCreator() && this.current() === 'archived');
}
