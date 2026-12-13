import { computed, DestroyRef, effect, inject, Injectable, signal } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { RouterStateSnapshot, TitleStrategy } from '@angular/router';

interface Subject {
  /** The group buy's, event's or product's name; empty until read. */
  name: () => string | undefined;
  /** The page is the thing itself: the name stands in for the page's own name. */
  alone: boolean;
}

/**
 * The browser tab's title (frontend.md「換頁」): 「頁面名稱・BuyGo」. The page
 * name is the route's `title`; a page about a group buy or an event adds its
 * name with `pageSubject`: 「出貨・日本代購・BuyGo」.
 */
@Injectable({ providedIn: 'root' })
export class PageTitle extends TitleStrategy {
  private readonly title = inject(Title);
  private readonly page = signal('');
  private readonly subject = signal<Subject | null>(null);

  readonly text = computed(() => {
    const subject = this.subject();
    const name = subject?.name()?.trim() ?? '';
    const page = name && subject?.alone ? '' : this.page();
    return [page, name, 'BuyGo'].filter((part) => !!part).join('・');
  });

  constructor() {
    super();
    effect(() => this.title.setTitle(this.text()));
  }

  override updateTitle(snapshot: RouterStateSnapshot): void {
    this.page.set(this.buildTitle(snapshot) ?? '');
  }

  /** Returns the function that takes the subject away again. */
  about(subject: Subject): () => void {
    this.subject.set(subject);
    return () => this.subject.update((now) => (now === subject ? null : now));
  }
}

/** Call in a page's constructor: puts what the page is about in the tab's title. */
export function pageSubject(name: Subject['name'], options: { alone?: boolean } = {}): void {
  const remove = inject(PageTitle).about({ name, alone: !!options.alone });
  inject(DestroyRef).onDestroy(remove);
}
