import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterLink } from '@angular/router';
import { UiIcon } from '../../shared/ui/icon/icon';
import { ContactLink } from './contact-link';

/** /terms: what the site is responsible for and what its users are. */
@Component({
  selector: 'app-terms-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiIcon, ContactLink],
  templateUrl: './terms-page.component.html',
  styleUrl: './legal-page.css',
})
export class TermsPageComponent {}
