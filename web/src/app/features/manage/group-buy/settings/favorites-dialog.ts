import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';

export interface FavoritesDialogData {
  favorites: UserRef[];
  /** The creator and current managers: shown ticked and locked. */
  alreadyIn: ReadonlySet<string>;
  /** 「這一團」 or 「這個活動」. */
  noun: string;
  /** The words of another list; unset, the managers' ones. */
  words?: { title: string; already: string; warn: string };
  /** AddManagersFromFavorites; rejects with an Error whose message is the reason. */
  add: (userIds: string[]) => Promise<unknown>;
  /** RemoveFavoriteManager; the only way to take someone who left off the list. */
  removeFavorite: (userId: string) => Promise<void>;
}

/** 從常用管理員加入. */
@Component({
  selector: 'app-favorites-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiChoice, UiDialogCancel, UiDialogFrame],
  template: `
    <ui-dialog-frame [title]="words.title" [error]="error()" style="max-height: 80vh">
      @if (people().length === 0) {
        <p>常用名單是空的。</p>
      } @else {
        <ul class="people">
          @for (user of people(); track user.id) {
            <li>
              <ui-choice>
                <input
                  type="checkbox"
                  [checked]="isIn(user.id) || picked().has(user.id)"
                  [disabled]="isIn(user.id) || ref.submitting()"
                  (change)="toggle(user.id, $any($event.target).checked)"
                /><span class="who"
                  ><strong>{{ user.displayName }}</strong>
                  @if (isIn(user.id)) {
                    <small>{{ words.already }}</small>
                  }
                </span>
              </ui-choice>
              <button
                uiButton="text"
                type="button"
                [submitting]="removing() === user.id"
                [disabled]="ref.submitting()"
                [attr.aria-label]="'把 ' + user.displayName + ' 移出常用名單'"
                (click)="remove(user)"
              >
                移出名單
              </button>
            </li>
          }
        </ul>
      }
      <p class="warn">{{ words.warn }}</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [disabled]="picked().size === 0"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          加入 {{ picked().size }} 位
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .people {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    .people li {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      border-top: 1px solid var(--line);
    }
    .who {
      display: flex;
      flex-direction: column;
    }
    .who small {
      color: var(--text-muted);
      font-size: 13px;
    }
    .warn {
      margin: 0;
      padding: 10px 12px;
      border-radius: var(--radius-card);
      background: var(--warn-bg);
      color: var(--warn);
      font-size: 13px;
    }
  `,
})
export class FavoritesDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<FavoritesDialogData>(DIALOG_DATA);
  protected readonly words = this.data.words ?? {
    title: '從常用管理員加入',
    already: `已經是${this.data.noun}的管理員`,
    warn: '勾選的人會直接成為管理員，不用再接受邀請。管理員看得到所有成員的收件資料與付款紀錄。',
  };
  protected readonly people = signal(this.data.favorites);
  protected readonly picked = signal<ReadonlySet<string>>(new Set());
  protected readonly removing = signal('');
  protected readonly error = signal('');

  protected isIn(id: string): boolean {
    return this.data.alreadyIn.has(id);
  }

  protected toggle(id: string, on: boolean): void {
    this.picked.update((set) => {
      const next = new Set(set);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  protected async remove(user: UserRef): Promise<void> {
    this.error.set('');
    this.removing.set(user.id);
    try {
      await this.data.removeFavorite(user.id);
      this.people.update((list) => list.filter((u) => u.id !== user.id));
      this.toggle(user.id, false);
    } catch (err) {
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    } finally {
      this.removing.set('');
    }
  }

  protected async confirm(): Promise<void> {
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.add([...this.picked()]);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
