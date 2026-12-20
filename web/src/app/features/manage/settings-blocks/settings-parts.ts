import { afterNextRender, computed, ElementRef, inject, Injector, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import type { AbstractControl } from '@angular/forms';

export interface SettingsPartsOptions<P extends string> {
  form: AbstractControl;
  /** Every part of the page and what the index and the save bar call it. */
  names: Record<P, string>;
  /** The controls a part holds: a change or a mistake in one of them is the part's. */
  controlsOf: (part: P) => AbstractControl[];
  /** A mistake that sits on the form itself (an end before a start) and belongs to a part. */
  alsoWrong?: (part: P) => boolean;
  /** The parts open when the page arrives. */
  open: P[];
  /** False where everything is new (a page that creates): no part is marked 改過. */
  marks: boolean;
}

/**
 * What a settings page in parts keeps track of (frontend.md「設定頁」), shared
 * by group buys and events: which parts are open, which hold an unsaved
 * change, which optional fields were brought out with 「加上⋯」, and moving
 * to a part from the index or to a mistake on save. Make it in a field
 * initializer of the page (it injects the page's element).
 */
export class SettingsParts<P extends string> {
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly tick = signal(0);
  private readonly open: ReturnType<typeof signal<ReadonlySet<P>>>;
  /** Optional fields brought out while still empty, by their control. */
  private readonly extra = signal<ReadonlySet<AbstractControl>>(new Set());

  /**
   * Counts every change of the form; a computed that reads the form calls it
   * first. It moves after the event that caused it has finished, because a
   * control is often marked dirty just after its value is set.
   */
  readonly changes = this.tick.asReadonly();
  readonly dirty = computed(() => this.tick() >= 0 && this.o.form.dirty);
  /** The parts with a change that is not saved yet. */
  readonly changed = computed<ReadonlySet<P>>(() => {
    this.tick();
    const found = new Set<P>();
    for (const part of Object.keys(this.o.names) as P[]) {
      if (this.o.controlsOf(part).some((control) => control.dirty)) found.add(part);
    }
    return found;
  });
  /** 「基本資料、收款」: what the save bar says was changed. */
  readonly changedNames = computed(() =>
    [...this.changed()].map((part) => this.o.names[part]).join('、'),
  );

  constructor(private readonly o: SettingsPartsOptions<P>) {
    this.open = signal<ReadonlySet<P>>(new Set(o.open));
    o.form.events
      .pipe(takeUntilDestroyed())
      .subscribe(() => queueMicrotask(() => this.tick.update((n) => n + 1)));
  }

  isOpen(part: P): boolean {
    return this.open().has(part);
  }

  setOpen(part: P, open: boolean): void {
    if (this.open().has(part) === open) return;
    this.open.update((set) => {
      const next = new Set(set);
      if (open) next.add(part);
      else next.delete(part);
      return next;
    });
  }

  /** 「改過」 beside a part with an unsaved change. */
  markOf(part: P): string {
    return this.o.marks && this.changed().has(part) ? '改過' : '';
  }

  /** A line of the index: `changed` is the dot beside it. */
  line(id: P, label = this.o.names[id]): { id: P; label: string; changed: boolean } {
    return { id, label, changed: this.changed().has(id) };
  }

  /** An optional field is on the page once it holds something, was asked for, or is wrong. */
  showing(control: AbstractControl<string>): boolean {
    return control.value !== '' || this.extra().has(control) || control.invalid;
  }

  /** 「加上⋯」: brings the fields out and moves into the one `selector` finds. */
  bringOut(controls: AbstractControl[], selector: string): void {
    this.extra.update((set) => new Set([...set, ...controls]));
    this.focus(() => this.host.nativeElement.querySelector<HTMLElement>(selector));
  }

  /** Saved or put back: fields brought out and left empty fold away again. */
  forgetExtra(): void {
    this.extra.set(new Set());
  }

  /** A line of the index: opens the part with that `id` and moves there. */
  goTo(id: string): void {
    if (id in this.o.names) this.setOpen(id as P, true);
    afterNextRender(
      () => {
        const part = this.host.nativeElement.querySelector<HTMLElement>(`#${id}`);
        part?.scrollIntoView?.({ block: 'start' });
        (part?.querySelector<HTMLElement>('summary') ?? part)?.focus({ preventScroll: true });
      },
      { injector: this.injector },
    );
  }

  /** A refused save: every folded part with a mistake opens, and focus moves to the first field that is wrong. */
  showMistakes(): void {
    for (const part of Object.keys(this.o.names) as P[]) {
      const wrong =
        this.o.controlsOf(part).some((control) => control.invalid) || !!this.o.alsoWrong?.(part);
      if (wrong) this.setOpen(part, true);
    }
    this.focus(() => this.host.nativeElement.querySelector<HTMLElement>('[aria-invalid="true"]'));
  }

  private focus(find: () => HTMLElement | null): void {
    afterNextRender(() => find()?.focus(), { injector: this.injector });
  }
}
