import { ChangeDetectionStrategy, Component } from '@angular/core';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { ContactLink } from './contact-link';

/**
 * /privacy: what the site collects, who sees it and how long it is kept.
 * Every sentence describes what the code does: the purge after 90 days
 * (GB-22, EV-04), who may read an order (OR-14), session lifetimes (A-13),
 * backups (deploy/README.md). When one of those changes, change this page
 * and its date with it.
 */
@Component({
  selector: 'app-privacy-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiPage, UiPageHeader, ContactLink],
  templateUrl: './privacy-page.component.html',
  styleUrl: './legal-page.css',
})
export class PrivacyPageComponent {}
