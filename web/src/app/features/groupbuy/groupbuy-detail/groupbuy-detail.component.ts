import { Component, OnInit, inject, computed, ChangeDetectionStrategy } from '@angular/core';
import { NgOptimizedImage } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { AuthService } from '../../../core/auth/auth.service';
import { UiContainerComponent } from '../../../shared/legacy/ui-container/ui-container.component';
import { UiBtnComponent } from '../../../shared/legacy/ui-btn/ui-btn.component';
import { CurrencySymbolPipe } from '../../../shared/pipes/currency-symbol.pipe';
import { GroupBuy, Product } from '../../../core/api/gen/buygo/v1/groupbuy_pb';

/**
 * Browse a group buy and its products. Ordering was removed in work item 2-0
 * and is rebuilt in stage 3.
 */
@Component({
  selector: 'app-groupbuy-detail',
  imports: [UiContainerComponent, UiBtnComponent, RouterLink, CurrencySymbolPipe, NgOptimizedImage],
  templateUrl: './groupbuy-detail.component.html',
  styleUrl: './groupbuy-detail.component.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GroupBuyDetailComponent implements OnInit {
  groupBuyService = inject(GroupBuyService);
  authService = inject(AuthService);
  route = inject(ActivatedRoute);

  canManage = computed(() => {
    const user = this.authService.user();
    const project = this.groupBuyService.currentGroupBuy();
    if (!user || !project) return false;
    return project.creator?.id === user.id || project.managers.some((m) => m.id === user.id);
  });

  /**
   * Whether to show the price in the source currency: the product has one
   * and is converted at a rate other than 1. A product without its own rate
   * uses the group buy's; rates are decimal strings.
   */
  showsOriginalPrice(product: Product, groupBuy: GroupBuy): boolean {
    const rate = product.exchangeRate || groupBuy.exchangeRate;
    return Number(product.priceOriginal) > 0 && Number(rate) !== 1;
  }

  ngOnInit() {
    this.route.paramMap.subscribe((params) => {
      const id = params.get('id');
      if (id) {
        this.groupBuyService.loadGroupBuy(id);
      }
    });
  }
}
