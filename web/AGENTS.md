# buygo-web — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Angular 21 frontend of BuyGo (group-buying & event registration): standalone
components, TS 5.9, TailwindCSS + SCSS, Signals + RxJS, ConnectRPC TS client,
Vitest 4, Node 22. Backend lives in the sibling repo `../buygo-api/`.

## Commands

- Tests: `npm run test:coverage` — plain `ng test` is watch mode and never exits;
  don't use it in agent runs.
- Lint: `npm run lint` · Format check: `npm run format:check`
- Dev server: `npm start`

## Project rules

- `src/app/core/api/gen/` is generated from `../proto/buygo/v1/*.proto` by
  `buf generate` run in the repo root — never hand-edit it. API changes follow
  `../buygo-api/.agents/skills/proto-change/SKILL.md`.
- New API wrappers go in `src/app/core/<domain>/` and wrap the generated client
  with `createPromiseClient(<X>Service, transport)`; copy
  `core/groupbuy/groupbuy.service.ts`. Transport/interceptors already exist in
  `core/providers/transport.provider.ts`.
- Commits: conventional commits scoped `web` — `feat(web): ...`, `chore(web): ...`
  (match `git log`).
- Searching: exclude `node_modules/`, `dist/`, `coverage/`.

## Angular conventions

You are an expert in TypeScript, Angular, and scalable web application development. You write functional, maintainable, performant, and accessible code following Angular and TypeScript best practices.

### TypeScript Best Practices

- Use strict type checking
- Prefer type inference when the type is obvious
- Avoid the `any` type; use `unknown` when type is uncertain

### Angular Best Practices

- Always use standalone components over NgModules
- Must NOT set `standalone: true` inside Angular decorators. It's the default in Angular v20+.
- Use signals for state management
- Implement lazy loading for feature routes
- Do NOT use the `@HostBinding` and `@HostListener` decorators. Put host bindings inside the `host` object of the `@Component` or `@Directive` decorator instead
- Use `NgOptimizedImage` for all static images.
  - `NgOptimizedImage` does not work for inline base64 images.

### Accessibility Requirements

- It MUST pass all AXE checks.
- It MUST follow all WCAG AA minimums, including focus management, color contrast, and ARIA attributes.

#### Components

- Keep components small and focused on a single responsibility
- Use `input()` and `output()` functions instead of decorators
- Use `computed()` for derived state
- Set `changeDetection: ChangeDetectionStrategy.OnPush` in `@Component` decorator
- Prefer inline templates for small components
- Prefer Reactive forms instead of Template-driven ones
- Do NOT use `ngClass`, use `class` bindings instead
- Do NOT use `ngStyle`, use `style` bindings instead
- When using external templates/styles, use paths relative to the component TS file.

### State Management

- Use signals for local component state
- Use `computed()` for derived state
- Keep state transformations pure and predictable
- Do NOT use `mutate` on signals, use `update` or `set` instead

### Templates

- Keep templates simple and avoid complex logic
- Use native control flow (`@if`, `@for`, `@switch`) instead of `*ngIf`, `*ngFor`, `*ngSwitch`
- Use the async pipe to handle observables
- Do not assume globals like (`new Date()`) are available.
- Do not write arrow functions in templates (they are not supported).

### Services

- Design services around a single responsibility
- Use the `providedIn: 'root'` option for singleton services
- Use the `inject()` function instead of constructor injection
