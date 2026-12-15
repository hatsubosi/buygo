import type { FullConfig } from '@playwright/test';

const START_HINT: Record<string, string> = {
  stack: 'from the repo root run: docker compose -f deploy/docker-compose.yml up --build -d',
  dev: 'in web/ run: npm start',
  flows: 'start the API with BUYGO_DEV_LOGIN=true, then in web/ run: npm start',
  smoke: 'deploy it first (deploy/README.md) and check BASE_URL, e.g. https://example.com',
  manual: 'start the API with BUYGO_DEV_LOGIN=true, then in web/ run: npm start',
};

// Fails the whole run before any test starts if a selected project's
// baseURL does not answer "/" with HTTP 200.
export default async function globalSetup(config: FullConfig): Promise<void> {
  const problems: string[] = [];
  for (const project of config.projects) {
    const url = project.use.baseURL;
    if (!url) continue;
    const hint = START_HINT[project.name] ?? 'start it';
    try {
      const res = await fetch(new URL('/', url), { signal: AbortSignal.timeout(5000) });
      if (res.status !== 200) {
        problems.push(
          `${project.name}: ${url} answered HTTP ${res.status}, expected 200. To start it, ${hint}`,
        );
      }
    } catch (err) {
      const reason = err instanceof Error ? err.message : String(err);
      problems.push(`${project.name}: ${url} is not reachable (${reason}). To start it, ${hint}`);
    }
  }
  if (problems.length > 0) {
    throw new Error(`E2E precondition failed, nothing was tested:\n  - ${problems.join('\n  - ')}`);
  }
}
