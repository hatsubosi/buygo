import type { ActivatedRoute } from '@angular/router';

/** The `:id` of /manage/g/:id, read from the page's route or the frame's above it. */
export function groupBuyIdOf(route: ActivatedRoute): string {
  for (const r of route.snapshot.pathFromRoot.slice().reverse()) {
    const id = r.paramMap.get('id');
    if (id) return id;
  }
  return '';
}
