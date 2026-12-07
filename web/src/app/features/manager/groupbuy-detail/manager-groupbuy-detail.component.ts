import {
  Component,
  inject,
  input,
  effect,
  ViewChild,
  ChangeDetectionStrategy,
} from '@angular/core';
import { DatePipe } from '@angular/common';
import { RouterLink, Router } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { AuthService } from '../../../core/auth/auth.service';
import { UiContainerComponent } from '../../../shared/legacy/ui-container/ui-container.component';
import { UiBtnComponent } from '../../../shared/legacy/ui-btn/ui-btn.component';
import { UiDialogComponent } from '../../../shared/legacy/ui-dialog/ui-dialog.component';
import { ToastService } from '../../../shared/legacy/ui-toast/toast.service';
import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { toGroupBuyStatusLabel } from '../../../shared/utils/status-mapper';
import { type Timestamp, timestampDate } from '@bufbuild/protobuf/wkt';

@Component({
  selector: 'app-manager-groupbuy-detail',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiContainerComponent,
    UiBtnComponent,
    DatePipe,
    FormsModule,
    UiDialogComponent,
  ],
  templateUrl: './manager-groupbuy-detail.component.html',
  styleUrl: './manager-groupbuy-detail.component.css',
})
export class ManagerGroupBuyDetailComponent {
  groupBuyService = inject(GroupBuyService);
  auth = inject(AuthService);
  router = inject(Router);
  toastService = inject(ToastService);

  // Router input
  id = input<string>();

  @ViewChild(UiDialogComponent) dialog!: UiDialogComponent;

  constructor() {
    effect(() => {
      const p = this.project();
      const user = this.auth.user();
      if (p && user) {
        if (user.role === UserRole.SYSADMIN) return;

        const isCreator = p.creator?.id === user.id;
        const isManager = p.managers.some((m) => m.id === user.id);

        if (!isCreator && !isManager) {
          this.router.navigate(['/manager']);
        }
      }
    });

    // Load project
    effect(() => {
      const id = this.id();
      if (id) {
        this.groupBuyService.loadGroupBuy(id);
      }
    });
  }

  project = this.groupBuyService.currentGroupBuy;
  products = this.groupBuyService.currentProducts;

  getProjectStatus(status: number): string {
    return toGroupBuyStatusLabel(status);
  }

  toDate(ts?: Timestamp | null): Date | null {
    return ts ? timestampDate(ts) : null;
  }

  async updateStatus(status: number) {
    const p = this.project();
    if (!p) return;

    let action: string;
    switch (status) {
      case 2:
        action = 'publish';
        break;
      case 3:
        action = 'end';
        break;
      case 4:
        action = 'archive';
        break;
      default:
        return;
    }

    const confirmed = await this.dialog.open({
      title: `Confirm ${action}`,
      message: `Are you sure you want to ${action} this project?`,
      type: status === 3 || status === 4 ? 'destructive' : 'default',
      confirmText: 'Yes, proceed',
      cancelText: 'Cancel',
    });

    if (!confirmed) return;

    this.groupBuyService.updateGroupBuy(
      p.id,
      p.title,
      p.description,
      status,
      this.products(),
      p.coverImageUrl,
      p.deadline ? timestampDate(p.deadline) : undefined,
      p.shippingConfigs,
    );

    this.toastService.show(`Project status updated to ${action}`, 'success');
  }

  copyPublicLink() {
    const p = this.project();
    if (!p) return;
    const url = `${window.location.origin}/groupbuy/${p.id}`;
    navigator.clipboard.writeText(url).then(() => {
      this.toastService.show('Public link copied to clipboard!', 'success');
    });
  }
}
