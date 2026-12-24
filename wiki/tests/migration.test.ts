import { expect, test } from 'bun:test';
import { readdir } from 'node:fs/promises';
import config from '../sourcey.config';

const output = new URL('../dist/', import.meta.url);
const stylesheet = await Bun.file(new URL('../style.css', import.meta.url)).text();
const emailTemplates = [
  ['invitation', 'Organization invitation'],
  ['deletion-scheduled', 'Deletion scheduled'],
  ['deletion-cancelled', 'Deletion cancelled'],
  ['account-deleted', 'Account deleted'],
];
const routes = [
  ['index', 'Introduction'],
  ['prd', 'PRD'],
  ['tech-stack', 'Tech stack'],
  ['system-design', 'System design'],
  ['database-schema', 'Database schema'],
  ['design', 'Design'],
  ['project-management-plan', 'Project management plan'],
  ['references', 'References'],
  ['api', 'Keysy API'],
  ['auth', 'Keysy Auth API'],
  ['notify/overview', 'Introduction'],
  ...emailTemplates.map(([alias, title]) => [`notify/templates/${alias}`, title]),
  ['kms/overview', 'Introduction'],
  ['cli/overview', 'Introduction'],
  ['cli/endpoints', 'Endpoint overview'],
  ['dashboard/overview', 'Introduction'],
  ['dashboard/figma', 'Figma'],
  ['dashboard/components', 'Components'],
];

async function matches(html: string, selector: string) {
  const attributes: Record<string, string>[] = [];
  await new HTMLRewriter().on(selector, {
    element(element) { attributes.push(Object.fromEntries(element.attributes)); },
  }).transform(new Response(html)).text();
  return attributes;
}

test('navigation gives each service a section and includes references under Overview', async () => {
  expect(config.navigation.tabs.map((tab) => tab.tab)).toEqual(['Overview', 'API', 'Auth', 'Notify', 'KMS', 'CLI', 'Dashboard']);
  expect(config.prettyUrls).toBe('strip');
  const html = await Bun.file(new URL('index.html', output)).text();
  expect((await matches(html, '#sidebar nav[aria-label="Overview"] a')).map(({ href }) => href)).toEqual([
    '/', '/prd', '/tech-stack', '/system-design', '/database-schema', '/design', '/project-management-plan', '/references',
  ]);
});

test('the public origin is the confirmed documentation domain', () => {
  expect(config.siteUrl).toBe('https://wiki.keysy.net');
});

// API and Auth publish one page per operation and model beside their overviews.
const referencePage = /^(api|auth)\/(operations|models)\//;

async function operationCount(spec: 'api' | 'auth', includeOptions = true) {
  const yaml = await Bun.file(new URL(`../../openapi/${spec}.yaml`, import.meta.url)).text();
  const operations = yaml.match(/^    (get|put|post|delete|patch|options):$/gm) ?? [];
  return operations.filter((operation) => includeOptions || operation.trim() !== 'options:').length;
}

for (const [service, model] of [['api', 'me'], ['auth', 'error']]) {
  test(`the ${service} introduction omits the Models list while model pages are published`, async () => {
    const html = await Bun.file(new URL(`${service}.html`, output)).text();
    expect(await matches(html, '#content-area h2#models')).toHaveLength(0);
    expect(await Bun.file(new URL(`${service}/models/${model}.html`, output)).exists()).toBe(true);
  });
}

test('Notify lists each email template in the sidebar and marks the current page', async () => {
  const sidebar = '#sidebar nav[aria-label="Notify"]';
  const links = ['/notify/overview', ...emailTemplates.map(([alias]) => `/notify/templates/${alias}`)];
  for (const link of links) {
    const html = await Bun.file(new URL(`${link.slice(1)}.html`, output)).text();
    expect((await matches(html, `${sidebar} a`)).map(({ href }) => href)).toEqual(links);
    expect((await matches(html, `${sidebar} a[aria-current="page"]`)).map(({ href }) => href)).toEqual([link]);
  }
});

test('each Notify template page shows its own fields, variables, and email preview without tabs', async () => {
  for (const [alias] of emailTemplates) {
    const html = await Bun.file(new URL(`notify/templates/${alias}.html`, output)).text();
    expect(await matches(html, '#content-area [role="tablist"]')).toHaveLength(0);
    expect(await matches(html, '#content-area table')).toHaveLength(2);
    const src = `/notify/email-templates/${alias}.html`;
    expect((await matches(html, '#content-area [data-sourcey-module] iframe[title]:not([scrolling])')).map((iframe) => iframe.src)).toEqual([src]);
    const email = await Bun.file(new URL(src.slice(1), output)).text();
    expect(email).toContain('https://keysy.net/email/keysy-logo.png');
    expect(email).not.toContain('{{{');
    // A link would navigate the preview iframe away from the email.
    expect(email).not.toMatch(/<a\b[^>]*\bhref=/);
  }
});

test('Notify redirects its former endpoints and email preview pages', async () => {
  const redirects = await Bun.file(new URL('_redirects', output)).text();
  expect(redirects).toContain('/notify/endpoints /notify/overview 301');
  expect(redirects).toContain('/notify/email-preview /notify/templates/invitation 301');
});

test('the former audit overview redirects to the database schema', async () => {
  const redirects = await Bun.file(new URL('_redirects', output)).text();
  expect(redirects).toContain('/audit/overview /database-schema 301');
});

test('the former audit Markdown page links to the database schema export', async () => {
  const markdown = await Bun.file(new URL('audit/overview.md', output)).text();
  const links = [...markdown.matchAll(/\]\(([^)]+)\)/g)].map(([, href]) => href);
  expect(links).toEqual(['/database-schema.md']);
});

test('the former Notify Markdown page links to all four template exports', async () => {
  const markdown = await Bun.file(new URL('notify/email-preview.md', output)).text();
  const links = [...markdown.matchAll(/\]\(([^)]+)\)/g)].map(([, href]) => href);
  expect(links).toEqual(emailTemplates.map(([alias]) => `/notify/templates/${alias}.md`));
});

test('the sitemap uses absolute URLs on the documentation domain', async () => {
  const sitemap = await Bun.file(new URL('sitemap.xml', output)).text();
  const locations = [...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map((match) => match[1]!.replace('https://wiki.keysy.net/', ''));
  expect(locations.filter((location) => !referencePage.test(location))).toEqual(routes.map(([route]) => route === 'index' ? '' : route!));
  for (const spec of ['api', 'auth'] as const) {
    expect(locations.filter((location) => location.startsWith(`${spec}/operations/`))).toHaveLength(await operationCount(spec));
  }
});

test('only documentation pages and declared HTML assets are published', async () => {
  const files = (await readdir(output, { recursive: true })).filter((file) => file.endsWith('.html'));
  expect(files.filter((file) => !referencePage.test(file)).sort()).toEqual([
    ...routes.map(([route]) => `${route}.html`),
    'architecture/system-architecture.html', 'architecture/system-architecture-vertical.html', '404.html',
    'audit/overview/index.html',
    'notify/endpoints/index.html', 'notify/email-preview/index.html',
    ...emailTemplates.map(([alias]) => `notify/email-templates/${alias}.html`),
  ].sort());
  for (const spec of ['api', 'auth'] as const) {
    expect(files.filter((file) => file.startsWith(`${spec}/operations/`))).toHaveLength(await operationCount(spec));
  }
});

test('system design embeds the interactive architecture and preserves its public assets', async () => {
  const html = await Bun.file(new URL('system-design.html', output)).text();
  const [viewer] = await matches(html, '#content-area iframe');
  expect(viewer?.src).toBe('/architecture/system-architecture.html?present=1');
  expect(viewer?.title).toBe('Keysy system architecture');
  const [component] = await matches(html, '#content-area [data-sourcey-module]');
  expect(component?.['data-sourcey-module']).toBeDefined();
  expect(await matches(html, '#content-area a[href="/architecture/system-architecture.html"]')).toHaveLength(0);
  expect(await matches(html, '#content-area a[href="/architecture/system-architecture.json"]')).toHaveLength(0);
  for (const filename of [
    'system-architecture.html', 'system-architecture.json',
    'system-architecture-vertical.html', 'system-architecture-vertical.json',
  ]) {
    const path = `architecture/${filename}`;
    expect(await Bun.file(new URL(path, output)).arrayBuffer()).toEqual(
      await Bun.file(new URL(`../public/${path}`, import.meta.url)).arrayBuffer(),
    );
  }
  const source = await Bun.file(new URL('architecture/system-architecture.json', output)).json();
  expect(source.meta.title).toBe('Keysy System Architecture');
  expect(source.components.length).toBeGreaterThan(0);
});

test('the architecture page reclaims the empty outline column for responsive layouts', async () => {
  const html = await Bun.file(new URL('system-design.html', output)).text();
  expect(await matches(html, '#docs > div > div[aria-hidden="true"]')).toHaveLength(1);
  expect(await matches(html, '#docs > div > #content-area iframe.architecture-diagram')).toHaveLength(1);
  expect(await matches(html, '#toc')).toHaveLength(0);
  expect(html).toMatch(/#sourcey #docs > div:has\(iframe\.architecture-diagram\) > div\[aria-hidden='true'\]\s*\{\s*display: none;\s*\}/);
  const prd = await Bun.file(new URL('prd.html', output)).text();
  expect(await matches(prd, '#toc')).toHaveLength(1);
  expect(await matches(prd, 'iframe.architecture-diagram')).toHaveLength(0);
});

test('the architecture reads left to right, with email delivery below notify', async () => {
  const source = await Bun.file(new URL('../public/architecture/system-architecture.json', import.meta.url)).json();
  const nodes = new Map<string, { pos: number[]; size: number[] }>(source.components.map((node: { id: string }) => [node.id, node]));
  const mainPath = ['clients', 'api', 'supabase', 'notify'];
  for (let index = 1; index < mainPath.length; index++) {
    const previous = nodes.get(mainPath[index - 1]!)!;
    const next = nodes.get(mainPath[index]!)!;
    expect(next.pos[0]!).toBeGreaterThan(previous.pos[0]! + previous.size[0]!);
  }
  expect(nodes.get('resend')!.pos[0]).toBe(nodes.get('notify')!.pos[0]);
  expect(nodes.get('resend')!.pos[1]!).toBeGreaterThan(nodes.get('notify')!.pos[1]! + nodes.get('notify')!.size[1]!);
  expect(source.connections).toContainEqual(expect.objectContaining({ from: 'notify', to: 'resend', label: 'send' }));
});

test('the horizontal chart stays within five compact rows', async () => {
  const source = await Bun.file(new URL('../public/architecture/system-architecture.json', import.meta.url)).json();
  const rows = new Set(source.components.map((node: { pos: number[] }) => node.pos[1]));
  expect(rows.size).toBeLessThanOrEqual(5);
  expect(Math.max(...source.components.map((node: { pos: number[]; size: number[] }) => node.pos[1]! + node.size[1]!))).toBeLessThanOrEqual(520);
});

test('the horizontal api keeps the default node size', async () => {
  const source = await Bun.file(new URL('../public/architecture/system-architecture.json', import.meta.url)).json();
  const api = source.components.find((node: { id: string }) => node.id === 'api');
  expect(api.size).toEqual([140, 60]);
});

test('the vertical chart starts near the left edge instead of reserving the old Resend column', async () => {
  const source = await Bun.file(new URL('../public/architecture/system-architecture-vertical.json', import.meta.url)).json();
  const leftmostNode = Math.min(...source.components.map((node: { pos: number[] }) => node.pos[0]!));
  expect(leftmostNode).toBeGreaterThanOrEqual(30);
  expect(leftmostNode).toBeLessThanOrEqual(40);
});

test('the vertical api matches the standard node width', async () => {
  const source = await Bun.file(new URL('../public/architecture/system-architecture-vertical.json', import.meta.url)).json();
  const api = source.components.find((node: { id: string }) => node.id === 'api');
  expect(api.size[0]).toBe(140);
});

test('the restored vertical layout preserves the same architecture content and downward main path', async () => {
  const horizontal = await Bun.file(new URL('../public/architecture/system-architecture.json', import.meta.url)).json();
  const vertical = await Bun.file(new URL('../public/architecture/system-architecture-vertical.json', import.meta.url)).json();
  const semanticNodes = (source: typeof horizontal) => source.components.map(({ pos, size, ...node }: Record<string, unknown>) => node);
  const semanticEdges = (source: typeof horizontal) => source.connections.map((edge: Record<string, unknown>) => ({
    id: edge.id, from: edge.from, to: edge.to, label: edge.label, variant: edge.variant,
  }));
  expect(semanticNodes(vertical)).toEqual(semanticNodes(horizontal));
  expect(semanticEdges(vertical)).toEqual(semanticEdges(horizontal));
  expect(vertical.boundaries).toEqual(horizontal.boundaries);
  expect(vertical.cards).toEqual(horizontal.cards);
  const nodes = new Map<string, { pos: number[]; size: number[] }>(vertical.components.map((node: { id: string }) => [node.id, node]));
  const notify = nodes.get('notify')!;
  const resend = nodes.get('resend')!;
  expect(resend.pos[0]).toBe(notify.pos[0]);
  expect(resend.pos[1]!).toBeGreaterThan(notify.pos[1]! + notify.size[1]!);
  const mainPath = ['clients', 'api', 'supabase', 'notify', 'resend'];
  for (let index = 1; index < mainPath.length; index++) {
    expect(nodes.get(mainPath[index]!)!.pos[1]!).toBeGreaterThan(nodes.get(mainPath[index - 1]!)!.pos[1]!);
  }
});

for (const [route, title] of routes) {
  test(`${route} retains its route, title and native accessible controls`, async () => {
    const html = await Bun.file(new URL(`${route}.html`, output)).text();
    expect(html).toContain(`<h1`);
    expect(html).toContain(`${title}</h1>`);
    const publicUrl = `https://wiki.keysy.net/${route === 'index' ? '' : route}`;
    const [canonical] = await matches(html, 'link[rel="canonical"]');
    const [document] = await matches(html, 'html');
    expect(canonical?.href).toBe(publicUrl);
    expect(document?.lang).toBe('en');
    expect(await matches(html, 'link[rel="alternate"][hreflang]')).toHaveLength(0);
    expect(await matches(html, '.sourcey-section-tabs > a')).toHaveLength(7);
    const [activeTab] = await matches(html, '.sourcey-section-tabs > a[aria-current="page"]');
    const activeTabHref = ['api', 'auth'].includes(route!) ? `/${route}` : route!.includes('/') ? `/${route!.split('/')[0]}/overview` : '/';
    expect(activeTab?.href).toBe(activeTabHref);
    expect(await matches(html, '.sourcey-section-tabs > a[aria-current="page"] > div')).toHaveLength(1);
    expect(await matches(html, '#navbar a[aria-label="GitHub"] svg')).toHaveLength(1);
    expect(await matches(html, '#search-open-mobile')).toHaveLength(1);
    expect(await matches(html, '#theme-toggle')).toHaveLength(1);
    expect(await matches(html, '#navbar [data-drawer-slide]')).toHaveLength(1);
    expect(await matches(html, 'dialog#mobile-nav')).toHaveLength(1);
    expect(await matches(html, '#mobile-nav .sourcey-logo')).toHaveLength(1);
    expect(await matches(html, '#search-open svg, #search-open-mobile svg, #theme-toggle svg')).toHaveLength(4);
    expect(await matches(html, '#theme-toggle svg g')).toHaveLength(1);
    if (!['api', 'auth'].includes(route!)) {
      expect(await matches(html, '#content-area > header .h-5')).toHaveLength(1);
      // The KMS tab has one page, so it has no previous or next page.
      if (route !== 'kms/overview') {
        const [pagination] = await matches(html, '#content-area > nav');
        expect(pagination?.['aria-label']).toBe('Previous and next page');
        expect(stylesheet).toContain(`#sourcey #content-area > nav[aria-label='${pagination!['aria-label']}']`);
      }
      expect(await matches(html, '#content-area > div a[href="https://sourcey.com/docs"]')).toHaveLength(1);
    }
    expect(html).not.toContain('mobile-navigation.js');
    expect(html).toContain('@view-transition');
    expect(html).toContain('keysy-nav-slide-out');
    const markdown = await Bun.file(new URL(`${route}.md`, output)).text();
    expect(markdown).toContain(title!);
  });
}

test('tech stack names the frontend, backend, data, email and DevOps choices', async () => {
  const html = await Bun.file(new URL('tech-stack.html', output)).text();
  for (const choice of [
    'TypeScript', 'React', 'Go', 'Gin', 'GORM', 'Supabase', 'Dragonfly', 'PostgreSQL',
    'Cloudflare Workers', 'Resend', 'Grafana', 'OpenTelemetry', 'GitHub Actions', 'Fly.io', 'Grafana k6',
  ]) expect(html).toContain(choice);
  expect(html).not.toContain('Kafka');
});

test('both architecture layouts name Dragonfly as the Redis-compatible cache', async () => {
  for (const filename of ['system-architecture.json', 'system-architecture-vertical.json']) {
    const source = await Bun.file(new URL(`../public/architecture/${filename}`, import.meta.url)).json();
    const cache = source.components.find((node: { id: string }) => node.id === 'redis');
    expect(cache.label).toBe('Dragonfly');
    expect(cache.sublabel).toBe('Redis-compatible cache');
  }
});

test('the introduction lists every top-level repository directory', async () => {
  const html = await Bun.file(new URL('index.html', output)).text();
  const table = html.match(/<table[\s\S]*?<\/table>/)![0];
  const listed = [...table.matchAll(/<tr><td><code>([^<]+)<\/code><\/td>/g)].map((match) => match[1]!);
  const tracked = Bun.spawnSync(['git', 'ls-tree', '-d', '--name-only', 'HEAD'], { cwd: new URL('../..', import.meta.url).pathname });
  const directories = tracked.stdout.toString().trim().split('\n');
  expect(directories.length).toBeGreaterThan(0);
  expect(listed.sort()).toEqual(directories.map((directory) => `${directory}/`).sort());
});

test('the published client includes the patched drawer lifecycle and appearance handlers', async () => {
  const html = await Bun.file(new URL('index.html', output)).text();
  const scripts = await matches(html, 'script[src]');
  const client = (await Promise.all(scripts.map(({ src }) => {
    const path = new URL(src!, 'https://docs.invalid').pathname.slice(1);
    return Bun.file(new URL(path, output)).text();
  }))).join('\n');
  expect(client).toContain('CSSViewTransitionRule');
  expect(client).toContain('(width < 64rem) and (prefers-reduced-motion: no-preference)');
  expect(client).toContain('pageshow');
  expect(client).toContain('getAnimations');
  expect(client).toContain('keysy-theme-transition');
});

test('PRD requirements and endpoint callout content are published', async () => {
  const prd = await Bun.file(new URL('prd.html', output)).text();
  expect(await matches(prd, '#content-area h2')).toHaveLength(10);
  expect((await matches(prd, '#content-area h3')).map((heading) => heading.id)).toEqual([
    'members-and-roles', 'scopes-and-services', 'secrets-and-versions', 'audit-logs', 'notifications', 'account',
  ]);
  expect(prd).toContain('within the Developer’s scope as it stood before the operation.');
  expect(prd).toContain('Only the Owner and Admins can update a service’s name, paths, or assigned members.');
  expect(prd).toContain('Each org has exactly one Owner and any number of Admins and Developers.');
  expect(prd).toContain('Only the Owner can rename or delete the org or transfer the Owner role.');
  expect(prd).toContain('The Owner can change members between Admin and Developer and remove either role.');
  expect(prd).toContain('Admins can remove Developers and change their scopes.');
  expect(prd).toContain('Admins cannot make anyone an Admin, or change or remove Admins or the Owner.');
  expect(prd).not.toContain('The Owner and Admins can add or remove Admins and Developers');
  expect(prd).toContain('Every member can view the member list, which shows each member’s name, email, and role');
  expect(prd).toContain('Developers cannot see other members’ scopes and cannot change members.');
  expect(prd).not.toContain('Super Admin');
  expect(prd).toContain('Secret values are never recorded in audit logs.');
  expect(prd).toContain('100% of concurrent read/write tests return a complete');
  expect(prd).not.toContain('Product requirements have not been documented yet.');
  expect(prd).not.toContain('Notion is the source of truth');
  expect(prd).toContain('Secrets are not versioned individually.');
  expect(prd).toContain('Rolling back a folder creates a new version');
  expect(prd).toContain('A folder holds either secrets or subfolders, never both.');
  expect(prd).toContain('Save a Key File as a Secret');
  expect(prd).toContain('A secret value can span multiple lines.');
  expect(prd).not.toContain('secret’s version history');
});

test('API and Auth tabs render their OpenAPI contracts as the source of truth', async () => {
  expect(stylesheet).toMatch(/#sourcey #content-area > header \.h-5,\s*#sourcey #content-area > article > \.h-5,\s*#sourcey #content-area > article > header h1 \+ span \{\s*display: none;/);
  const api = await Bun.file(new URL('api.html', output)).text();
  expect(api).toContain('The Keysy API is the backend service behind the dashboard.');
  expect(api).toContain('openapi/api.yaml');
  expect(api).not.toContain('Roles are per org');
  for (const operation of ['Create an org', 'Rename an org', "List an org's members", "List an org's invitations", "Save a folder's secrets"]) {
    expect(api).toContain(operation);
  }
  const auth = await Bun.file(new URL('auth.html', output)).text();
  expect(auth).toContain('The Keysy authentication API.');
  expect(auth).not.toContain('(v0 draft)');
  expect(auth).toContain('openapi/auth.yaml');
  expect(auth).toContain('Finish Google sign-in');
  expect(auth).toContain('It signs users in with Google');
  // Each operation loads on its own page, so the overview stays small.
  for (const html of [api, auth]) expect(html.length).toBeLessThan(150_000);
  // The OpenAPI files keep their security contract; the wiki hides the Authentication sections.
  expect(stylesheet).toMatch(/#sourcey #authentication \{\s*display: none;/);
});

test('API and Auth sidebars show their general pages and list every endpoint by path, with cURL samples only', async () => {
  for (const [route, label, generalEntries, firstEntries, groupCount] of [
    ['api', 'API', ['Introduction', 'Database schema'], ['Account', 'GET', '/v0/me'], 7],
    ['auth', 'Auth', ['Introduction'], ['GET', '/v0/auth/google'], 0],
  ] as const) {
    const html = await Bun.file(new URL(`${route}.html`, output)).text();
    const sidebar = html.match(new RegExp(`<nav[^>]*aria-label="${label}"[^>]*>[\\s\\S]*?</nav>`))![0];
    const labels = [...sidebar.matchAll(/>([^<>]+)</g)].map((match) => match[1]!.trim()).filter(Boolean);
    const endpointLinks = (await matches(sidebar, 'a[href]')).map(({ href }) => href!).filter((href) => href.startsWith(`/${route}/operations/`));
    expect(labels.slice(0, 2 + generalEntries.length + firstEntries.length)).toEqual(['General', ...generalEntries, 'API endpoints', ...firstEntries]);
    // Sourcey publishes OPTIONS pages but omits them from sidebar navigation.
    expect(labels.filter((entry) => entry.startsWith('/'))).toHaveLength(await operationCount(route, false));
    expect(labels).toContain('/health');
    expect(endpointLinks).toHaveLength(await operationCount(route, false));
    expect(await matches(sidebar, 'details.sourcey-nav-group')).toHaveLength(groupCount);
    expect(await matches(sidebar, 'details.sourcey-nav-group[open]')).toHaveLength(0);
    expect(html).not.toContain('>Base URL<');
    const operation = await Bun.file(new URL(`.${endpointLinks[0]}.html`, output)).text();
    // The method badge sits beside the path title; the introduction already names the base URL.
    expect(await matches(operation, '[data-sourcey-operation] > header .method-badge')).toHaveLength(1);
    expect(operation).not.toContain('sourcey-endpoint');
    expect(await matches(operation, '[data-sourcey-operation] > .operation-layout > .sourcey-operation-examples')).toHaveLength(1);
    expect(operation).not.toContain('tryit-trigger');
    expect(operation).not.toContain('>JavaScript<');
    expect(operation).not.toContain('>Python<');
  }
});

test('the API sidebar links to the database schema page', async () => {
  const api = await Bun.file(new URL('api.html', output)).text();
  expect(await matches(api, '#sidebar nav[aria-label="API"] a[href="/database-schema"]')).toHaveLength(1);
});

test('the API sidebar groups member endpoints under People', async () => {
  const html = await Bun.file(new URL('api.html', output)).text();
  const group = html.match(/<details[^>]*><summary><span class="nav-group-label">People<\/span>[\s\S]*?<\/details>/)?.[0] ?? '';
  const links = await matches(group, 'a[href]');
  expect(links.map(({ href }) => href)).toEqual([
    '/api/operations/operation-v0-orgs-orgid-members-get',
    '/api/operations/operation-v0-orgs-orgid-members-userid-patch',
    '/api/operations/operation-v0-orgs-orgid-members-userid-delete',
    '/api/operations/operation-v0-orgs-orgid-leave-post',
    '/api/operations/operation-v0-orgs-orgid-transfer-ownership-post',
  ]);
});

test('the former Members anchor still reaches the People section', async () => {
  const html = await Bun.file(new URL('api.html', output)).text();
  expect(await matches(html, '#tag-people > #tag-members')).toHaveLength(1);
});

test('operation page headings show the endpoint path', async () => {
  for (const [route, path] of [
    ['api/operations/operation-v0-orgs-post', '/v0/orgs'],
    ['api/operations/operation-v0-orgs-orgid-patch', '/v0/orgs/{orgId}'],
    ['auth/operations/operation-v0-auth-google-get', '/v0/auth/google'],
  ]) {
    const html = await Bun.file(new URL(`${route}.html`, output)).text();
    expect(await matches(html, '[data-sourcey-operation] h1')).toHaveLength(1);
    expect(html).toMatch(new RegExp(`<h1[^>]*>${path}</h1>`));
  }
});

test('operation examples show the request and the success response only', async () => {
  const html = await Bun.file(new URL('api/operations/operation-v0-orgs-orgid-patch.html', output)).text();
  const examples = html.slice(html.indexOf('sourcey-operation-examples">'));
  expect(examples).toContain('>Request<');
  expect(examples).not.toContain('>Request Body<');
  expect(await matches(html, '.response-tab')).toHaveLength(0);
  expect(examples).toContain('Acme');
  expect(examples).not.toContain('INVALID_REQUEST');
  expect(stylesheet).toMatch(/#sourcey \.sourcey-operation-examples > \.code-group \+ \.code-group\s*\{\s*margin-top: 1rem;/);
  // Response headers stay in the OpenAPI files; each error reads as one line.
  expect(stylesheet).toContain("#sourcey #responses .schema-expandable:has(.param-in),");
  expect(stylesheet).toContain("#sourcey #responses .param-item:is([id^='response-4'], [id^='response-5']) > .schema-expandable,");
});

test('single-column operation pages read fields and responses before terminal examples', async () => {
  const html = await Bun.file(new URL('api/operations/operation-v0-orgs-orgid-patch.html', output)).text();
  const children = (await matches(html, '[data-sourcey-operation] > .operation-layout > *')).map(({ class: name }) => name);
  expect(children).toContain('operation-details');
  expect(children).toContain('sourcey-operation-examples');
  expect(children.indexOf('operation-details')).toBeLessThan(children.indexOf('sourcey-operation-examples'));
});

test('wide operation pages place the examples beside the description', () => {
  // Sourcey's container is the operation itself, which its own queries cannot lay out, so #content-area hosts one.
  expect(stylesheet).toMatch(/#sourcey #content-area:has\(> \[data-sourcey-operation\]\) \{\s*container: keysy-operation \/ inline-size;/);
  expect(stylesheet).toMatch(/@media \(width >= 1280px\) \{\s*@container keysy-operation \(width > 55rem\) \{\s*#sourcey \[data-sourcey-operation\] \{\s*display: grid;\s*grid-template:\s*'header header'\s*'intro examples'\s*'details examples' 1fr \/ minmax\(0, 1fr\) 28rem;/);
  expect(stylesheet).toContain('#sourcey [data-sourcey-operation] > .operation-layout {\n      display: contents;');
});

test('database schema Markdown exports both diagrams with descriptive alt text', async () => {
  const markdown = await Bun.file(new URL('database-schema.md', output)).text();
  expect(markdown).toContain('![Implemented Supabase tables](/architecture/implemented-schema.svg)');
  expect(markdown.slice(markdown.indexOf('## ERD'))).toContain('![Entity relationship diagram](/architecture/erd.svg)');
});

test('database schema renders the implemented schema and ERD images for both themes', async () => {
  const html = await Bun.file(new URL('database-schema.html', output)).text();
  for (const image of ['implemented-schema', 'erd']) {
    const [light, dark] = [`/architecture/${image}.svg`, `/architecture/${image}-dark.svg`];
    expect(await matches(html, `picture[data-sourcey-picture] source[data-light="${light}"][data-dark="${dark}"]`)).toHaveLength(2);
    for (const path of [light, dark]) expect(await Bun.file(new URL(`.${path}`, output)).exists()).toBe(true);
  }
});

test('database schema hides its outline to give the diagram the full width', async () => {
  const html = await Bun.file(new URL('database-schema.html', output)).text();
  expect(await matches(html, '#docs > div > #toc')).toHaveLength(1);
  expect(await matches(html, "#docs > div > #content-area img[src='/architecture/implemented-schema.svg']")).toHaveLength(1);
  expect(html).toMatch(/#sourcey #docs > div:has\(img\[src='\/architecture\/implemented-schema\.svg'\]\) > #toc\s*\{\s*display: none;\s*\}/);
});

test('the Dashboard tab lists its introduction, then one example image per component', async () => {
  const overview = await Bun.file(new URL('dashboard/overview.html', output)).text();
  expect(overview).toContain('UI Design');
  expect((await matches(overview, '#sidebar nav[aria-label="Dashboard"] a')).map(({ href }) => href)).toEqual([
    '/dashboard/overview', '/dashboard/figma', '/dashboard/components',
  ]);
  const figma = await Bun.file(new URL('dashboard/figma.html', output)).text();
  expect((await matches(figma, '#content-area .prose a[href]')).map(({ href }) => href)).toEqual([
    'https://www.figma.com/design/i1pA349chi1nTE88kWTR1e?node-id=82-821',
  ]);
  const html = await Bun.file(new URL('dashboard/components.html', output)).text();
  const components = [
    ['Button', 'button', 'Secondary, primary, danger, and danger outline buttons.'],
    ['IconButton', 'icon-button', 'Round help button and square more-options button.'],
    ['Dialog', 'dialog', 'Revoke session? Jordan-mbp will be signed out of the CLI. Cancel and Revoke actions.'],
    ['MoreMenu', 'more-menu', 'More-options button with an open menu containing two items.'],
    ['SaveBar', 'save-bar', 'Save bar states: 1 unsaved change with Discard and Save; saving with disabled Discard and a spinner; error with Discard and Try again.'],
    ['ThemeSwitch', 'theme-switch', 'Three theme switches with System, Light, and Dark selected in turn, using monitor, sun, and moon icons.'],
    ['LoadingSkeleton', 'loading-skeleton', 'Two rounded placeholder bars for loading content.'],
  ];
  const sections = html.slice(html.indexOf('<h2')).split('<h2').slice(1);
  expect(sections).toHaveLength(components.length);
  const markdown = await Bun.file(new URL('dashboard/components.md', output)).text();
  for (const [index, [name, slug, alt]] of components.entries()) {
    expect(sections[index]).toMatch(new RegExp(`^[^>]*>(?:<[^>]+>)*${name}<`));
    const [light, dark] = [`/dashboard/components/${slug}.svg`, `/dashboard/components/${slug}-dark.svg`];
    expect(await matches(sections[index]!, `picture[data-sourcey-picture] source[data-light="${light}"][data-dark="${dark}"]`)).toHaveLength(2);
    expect((await matches(sections[index]!, 'picture img')).map((image) => image.alt)).toEqual([alt]);
    expect(markdown).toContain(`![${alt}](${light})`);
  }
});

test('every member lists the org members by name, email, role, and deletion status only', async () => {
  const yaml = await Bun.file(new URL('../../openapi/api.yaml', import.meta.url)).text();
  const start = yaml.indexOf('operationId: listMembers\n');
  const operation = yaml.slice(start, yaml.indexOf('operationId:', start + 1));
  expect(operation).toContain("Lists an org's members. Any member of the org can call it.");
  expect(operation).toContain('The order is not specified. There is no pagination.');
  expect(operation).not.toMatch(/sorted by/i);
  expect(operation).not.toMatch(/avatar|cursor|nextCursor|Super Admin/i);
  const member = yaml.match(/^    Member:\n([\s\S]*?)^    \w/m)?.[1] ?? '';
  expect(member).toContain('required: [userId, name, email, role, deleting]');
  expect(member).toMatch(/^        deleting:\n          type: boolean$/m);
  expect(member).toContain('enum: [owner, admin, developer]');
  expect(member).not.toMatch(/avatar|access|createdAt|super_admin/i);
});

test('design links to the dashboard and web Figma files', async () => {
  const html = await Bun.file(new URL('design.html', output)).text();
  for (const href of [
    'https://www.figma.com/design/i1pA349chi1nTE88kWTR1e?node-id=82-821',
    'https://www.figma.com/design/SnKNkphMQKvrj8RmPigzao?node-id=0-1',
  ]) expect(html).toContain(`href="${href}"`);
});

test('collapsible endpoint group labels look like links, and their chevrons turn with the animation', async () => {
  expect(stylesheet).toMatch(/#sourcey \.sourcey-nav-group > summary \.nav-group-label \{\s*color: rgb\(var\(--color-gray-700\)\);\s*font-weight: 400;/);
  expect(stylesheet).toMatch(/\.dark #sourcey \.sourcey-nav-group > summary \.nav-group-label \{\s*color: rgb\(var\(--color-gray-400\)\);/);
  // Sourcey draws the desktop chevron with ::after inside #nav, and the drawer chevron with ::before.
  expect(stylesheet).toMatch(/#sourcey \.sourcey-nav-group\[open\]\[data-closing\] > summary::before,\s*#sourcey #nav \.sourcey-nav-group\[open\]\[data-closing\] > summary::after \{\s*transform: rotate\(-45deg\);/);
  expect(stylesheet).toMatch(/#sourcey \.sourcey-nav-group > summary::before,\s*#sourcey #nav \.sourcey-nav-group > summary::after \{\s*transition: transform var\(--keysy-spring-duration\) var\(--keysy-spring\);/);
  expect(stylesheet).not.toContain('::details-content');
  const generatedTheme = await Bun.file(new URL('../tokens.generated.css', import.meta.url)).text();
  expect(generatedTheme).toContain('--keysy-spring: linear(0, 0.06, 0.186,');
  expect(generatedTheme).toContain('--keysy-spring-duration: 600ms;');
});

test('references lists tool and guideline links without project-specific design links', async () => {
  const html = await Bun.file(new URL('references.html', output)).text();
  const links = (await matches(html, '#content-area a[href]')).map(({ href }) => href);
  expect(links).toEqual(expect.arrayContaining([
    'https://github.com/tt-a1i/archify',
    'https://github.com/southleft/figma-console-mcp',
    'https://github.com/multica-ai/andrej-karpathy-skills',
    'https://github.com/cloudflare/security-audit-skill',
  ]));
  expect(links).not.toContain('https://www.figma.com/design/SnKNkphMQKvrj8RmPigzao');
  expect(await Bun.file(new URL('development-tools.html', output)).exists()).toBe(false);
  const readme = await Bun.file(new URL('../../README.md', import.meta.url)).text();
  expect(readme).not.toContain('## References');
  expect(readme).not.toContain('https://github.com/multica-ai/andrej-karpathy-skills');
});

test('public favicon bytes are preserved and native search exports are generated', async () => {
  expect(await Bun.file(new URL('favicon.ico', output)).arrayBuffer()).toEqual(
    await Bun.file(new URL('../public/favicon.ico', import.meta.url)).arrayBuffer(),
  );
  for (const file of ['documents.json', 'llms.txt']) {
    expect(await Bun.file(new URL(file, output)).exists()).toBe(true);
  }
  const html = await Bun.file(new URL('index.html', output)).text();
  const [metadata] = await matches(html, 'meta[name="sourcey-search-indexes"]');
  const indexes = JSON.parse(metadata!.content!.replaceAll('&quot;', '"')) as string[];
  expect(indexes.length).toBeGreaterThan(0);
  for (const path of indexes) {
    const contextUrl = new URL(`.${path}`, output);
    const context = await Bun.file(contextUrl).json();
    expect(context.version).toBe(2);
    expect(context.chunks.length).toBeGreaterThan(0);
    expect(context.words.length).toBeGreaterThan(0);
    for (const [prefix, entries] of [['c', context.chunks], ['v', context.words]] as const) {
      for (let index = 0; index < entries.length; index++) {
        expect(await Bun.file(new URL(`${context.files}${prefix}${index}.json`, contextUrl)).json())
          .toBeArray();
      }
    }
    const directory = new URL(context.files, contextUrl);
    const fragments = (await readdir(directory)).filter((file) => /^f\d+\.json$/.test(file));
    expect(fragments.length).toBeGreaterThan(0);
    const rows = (await Promise.all(fragments.map(async (file) =>
      await Bun.file(new URL(file, directory)).json() as unknown[][],
    ))).flat().map((row) => row.slice(0, 2));
    for (const row of context.openings) expect(rows).toContainEqual([row.title, row.url]);
  }
});

test('search lists each OpenAPI overview by its sidebar label', async () => {
  const html = await Bun.file(new URL('api.html', output)).text();
  const [metadata] = await matches(html, 'meta[name="sourcey-search-indexes"]');
  const [path] = JSON.parse(metadata!.content!.replaceAll('&quot;', '"')) as string[];
  const contextUrl = new URL(`.${path}`, output);
  const { openings } = await Bun.file(contextUrl).json() as { openings: { title: string; url: string }[] };
  for (const url of ['/api', '/auth']) {
    expect(openings.filter((row) => row.url === url).map((row) => row.title)).toEqual(['Introduction']);
  }
});

test('all local page links, fragments and resource URLs resolve in the static output', async () => {
  for (const [route] of routes) {
    const html = await Bun.file(new URL(`${route}.html`, output)).text();
    const pageUrl = new URL(route === 'index' ? '/' : `/${route}`, config.siteUrl);
    for (const element of await matches(html, '[href], [src]')) {
      const target = new URL(element.href ?? element.src!, pageUrl);
      if (target.origin !== pageUrl.origin) continue;
      const path = decodeURIComponent(target.pathname.slice(1)) || 'index.html';
      const candidates = [path, `${path}.html`, `${path}/index.html`];
      const file = (await Promise.all(candidates.map(async (candidate) =>
        await Bun.file(new URL(candidate, output)).exists() ? candidate : undefined,
      ))).find(Boolean);
      expect(file, `${route}: ${target.pathname}`).toBeDefined();
      if (target.hash && file?.endsWith('.html')) {
        const destination = await Bun.file(new URL(file, output)).text();
        const ids = (await matches(destination, '[id]')).map((element) => element.id);
        expect(ids).toContain(decodeURIComponent(target.hash.slice(1)));
      }
    }
  }
});
