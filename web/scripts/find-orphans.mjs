// Lists source files nothing in the app uses: a component, directive or pipe
// file that no route and no other used file imports, and any other .ts file
// that cannot be reached from src/main.ts. Angular's build does not report
// these. Spec files do not count as users; `import type` does not count as a
// use of a component. The files angular.json swaps in (fileReplacements) count
// as used, and so do the test setup files. Prints one path per line and exits 1 when there are any.
//
// Run from web/: node scripts/find-orphans.mjs
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const web = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const src = join(web, 'src');
const generated = join(src, 'app/core/api/gen');

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name);
    if (path === generated) return [];
    return e.isDirectory() ? walk(path) : [path];
  });
}

function resolveImport(from, spec) {
  if (!spec.startsWith('.')) return undefined;
  const base = resolve(dirname(from), spec);
  return [base, `${base}.ts`, join(base, 'index.ts')].find(
    (p) => p.endsWith('.ts') && existsSync(p) && statSync(p).isFile(),
  );
}

/** The files a file imports, statically, by re-export or with import(). */
function importsOf(file) {
  const tree = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest);
  const found = [];
  const add = (node, typeOnly) => {
    const target = ts.isStringLiteral(node) && resolveImport(file, node.text);
    if (target) found.push({ target, typeOnly });
  };
  const visit = (node) => {
    if (ts.isImportDeclaration(node)) {
      const clause = node.importClause;
      const named = clause?.namedBindings;
      const onlyTypes =
        !!clause &&
        (clause.isTypeOnly ||
          (!clause.name &&
            !!named &&
            ts.isNamedImports(named) &&
            named.elements.length > 0 &&
            named.elements.every((e) => e.isTypeOnly)));
      add(node.moduleSpecifier, onlyTypes);
    } else if (ts.isExportDeclaration(node) && node.moduleSpecifier) {
      add(node.moduleSpecifier, node.isTypeOnly);
    } else if (
      ts.isCallExpression(node) &&
      node.expression.kind === ts.SyntaxKind.ImportKeyword &&
      node.arguments.length > 0
    ) {
      add(node.arguments[0], false);
    }
    ts.forEachChild(node, visit);
  };
  visit(tree);
  return found;
}

const files = walk(src).filter(
  (f) => f.endsWith('.ts') && !f.endsWith('.spec.ts') && !f.endsWith('.d.ts'),
);
if (files.length === 0) throw new Error(`no .ts files under ${src}`);

const roots = [join(src, 'main.ts')];
JSON.parse(readFileSync(join(web, 'angular.json'), 'utf8'), (key, value) => {
  if (key === 'fileReplacements') roots.push(...value.map((r) => join(web, r.with)));
  if (key === 'setupFiles') roots.push(...value.map((f) => join(web, f)));
  return value;
});

const imports = new Map(files.map((f) => [f, importsOf(f)]));

function reach(follow) {
  const seen = new Set();
  const queue = [...roots];
  while (queue.length > 0) {
    const file = queue.pop();
    if (seen.has(file)) continue;
    seen.add(file);
    for (const i of imports.get(file) ?? []) if (follow(i)) queue.push(i.target);
  }
  return seen;
}

const reachable = reach(() => true);
const used = reach((i) => !i.typeOnly);
const declares = /^@(Component|Directive|Pipe)\(/m;
const orphans = files.filter((f) =>
  declares.test(readFileSync(f, 'utf8')) ? !used.has(f) : !reachable.has(f),
);

for (const f of orphans) console.log(relative(web, f));
process.exitCode = orphans.length > 0 ? 1 : 0;
