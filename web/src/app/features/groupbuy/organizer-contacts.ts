import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import {
  OrganizerContactVisibility,
  type OrganizerContacts,
} from '../../core/api/gen/buygo/v1/common_pb';
import { platformLabel } from './checkout';

/** True when the contacts are set to be shown to everyone, guests included (GB-23). */
export function isPublic(contacts: OrganizerContacts | undefined): boolean {
  return !!contacts?.contacts.length && contacts.visibility === OrganizerContactVisibility.EVERYONE;
}

/**
 * 主辦人聯絡方式 (GB-23, EV-05): one line each (the label, then 「LINE · an_buygo」), as
 * plain text. Shows nothing when there are none; the page decides whether the
 * viewer is meant to see them (the server already leaves them out of what a
 * viewer may not read).
 */
@Component({
  selector: 'app-organizer-contacts',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (rows().length > 0) {
      <section aria-labelledby="organizer-contacts-heading" data-testid="organizer-contacts">
        <h2 id="organizer-contacts-heading">主辦人聯絡方式</h2>
        <ul>
          @for (r of rows(); track $index) {
            <li>
              <span class="label">{{ r.label }}</span>&ngsp;<span class="how">{{ r.how }}</span>
            </li>
          }
        </ul>
      </section>
    }
  `,
  styles: `
    :host {
      display: block;
    }
    section {
      display: flex;
      flex-direction: column;
      gap: 8px;
      padding: 14px;
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    h2 {
      margin: 0;
      font-size: 15px;
      font-weight: 700;
    }
    ul {
      display: flex;
      flex-direction: column;
      gap: 4px;
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      display: flex;
      flex-wrap: wrap;
      gap: 0 12px;
      overflow-wrap: anywhere;
    }
    .label {
      font-weight: 700;
    }
    .how {
      color: var(--text-muted);
    }
  `,
})
export class OrganizerContactsComponent {
  readonly contacts = input<OrganizerContacts | undefined>();

  protected readonly rows = computed(() =>
    (this.contacts()?.contacts ?? []).map((c) => ({
      label: c.label,
      how: `${platformLabel(c.platform)} · ${c.handle}`,
    })),
  );
}
