import { Component, inject, computed, OnInit, ChangeDetectionStrategy } from '@angular/core';
import { DatePipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { EventService } from '../../../core/event/event.service';
import { AuthService } from '../../../core/auth/auth.service';
import { UiContainerComponent } from '../../../shared/legacy/ui-container/ui-container.component';
import { UiBtnComponent } from '../../../shared/legacy/ui-btn/ui-btn.component';
import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { UiCardComponent } from '../../../shared/legacy/ui-card/ui-card.component';
import { toEventStatusLabel } from '../../../shared/utils/status-mapper';
import { type Timestamp, timestampDate } from '@bufbuild/protobuf/wkt';

@Component({
  selector: 'app-manager-dashboard',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiContainerComponent, UiBtnComponent, DatePipe, UiCardComponent],

  templateUrl: './manager-dashboard.component.html',
  styleUrl: './manager-dashboard.component.css',
})
export class ManagerDashboardComponent implements OnInit {
  auth = inject(AuthService);
  eventService = inject(EventService);

  ngOnInit() {
    this.eventService.loadManagerEvents();
  }

  isAdmin = computed(() => this.auth.user()?.role === UserRole.SYSADMIN);

  events = computed(() => this.eventService.managerEvents());

  getEventStatus(status: number): string {
    return toEventStatusLabel(status);
  }

  toDate(ts?: Timestamp | null): Date | null {
    return ts ? timestampDate(ts) : null;
  }
}
