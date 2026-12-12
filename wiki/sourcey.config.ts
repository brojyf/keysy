import { readFileSync } from 'node:fs';
import { defineConfig, markdown, openapi, type PageNavigation } from 'sourcey';
import { architectureDiagram } from './components/architecture-diagram';
import { emailTemplatePreview } from './components/email-template-preview';
import { themedImage } from './components/themed-image';
import { tokenDark, tokenLight, writeWikiTheme } from './design-tokens';

// Links to the Overview tab's Database schema page from a service tab's sidebar.
const databaseSchemaLink = { page: 'database-schema', tab: '', label: 'Database schema' };

// Lists each operation by its path, in spec order, from the `paths` block's fixed indentation.
// Grouped specs get one collapsed group per tag; short specs stay flat. OPTIONS preflights are left out.
function endpointNavigation(specPath: string, grouped: boolean, generalPages: PageNavigation[] = []) {
  const spec = readFileSync(new URL(specPath, import.meta.url), 'utf8');
  const tagGroups = new Map<string, { group: string; collapsed: boolean; pages: { operation: string; label: string }[] }>();
  let path = '';
  let operation = '';
  for (const line of spec.slice(spec.indexOf('\npaths:'), spec.indexOf('\ncomponents:')).split('\n')) {
    path = line.match(/^  (\/\S+):$/)?.[1] ?? path;
    const method = line.match(/^    (get|put|post|delete|patch|options):$/)?.[1];
    if (method) operation = method === 'options' ? '' : `${method.toUpperCase()} ${path}`;
    const tag = line.match(/^      tags: \[(.+)\]$/)?.[1];
    if (!tag || !operation) continue;
    if (!tagGroups.has(tag)) tagGroups.set(tag, { group: tag, collapsed: true, pages: [] });
    tagGroups.get(tag)!.pages.push({ operation, label: path });
  }
  const groups = [...tagGroups.values()];
  return [
    { group: 'General', pages: [{ page: 'introduction', label: 'Introduction' }, ...generalPages] },
    { group: 'API endpoints', pages: grouped ? groups : groups.flatMap((group) => group.pages) },
  ];
}

export default defineConfig({
  name: 'Keysy',
  titleSeparator: ' | ',
  siteUrl: 'https://wiki.keysy.net',
  logo: { light: './logo/light.svg', dark: './logo/dark.svg' },
  favicon: './favicon.svg',
  codeSamples: ['curl'],
  publicDir: './public',
  prettyUrls: 'strip',
  redirects: {
    '/notify/endpoints': '/notify/overview',
    '/notify/email-preview': '/notify/templates/invitation',
  },
  components: { ArchitectureDiagram: architectureDiagram, EmailTemplatePreview: emailTemplatePreview, ThemedImage: themedImage },
  theme: {
    name: 'default',
    colors: { primary: tokenLight['--color-accent']!, light: tokenDark['--color-accent']!, dark: tokenLight['--color-button']! },
    fonts: { sans: 'Geist', mono: 'Geist Mono' },
    layout: { sidebar: '16rem' },
    css: [writeWikiTheme(), './style.css'],
  },
  navbar: {
    links: [{ type: 'github', label: 'GitHub', href: 'https://github.com/brojyf/keysy' }],
  },
  navigation: {
    tabs: [
      {
        tab: 'Overview',
        slug: '',
        source: markdown({
          slugs: 'file',
          groups: [{ group: 'General', pages: ['index', 'prd', 'tech-stack', 'system-design', 'database-schema', 'design', 'project-management-plan', 'references'] }],
        }),
      },
      {
        tab: 'API',
        slug: 'api',
        source: openapi('../openapi/api.yaml'),
        navigation: endpointNavigation('../openapi/api.yaml', true, [databaseSchemaLink]),
        anchors: { introduction: { 'tag-members': 'tag-people' } },
        reference: { split: 'operations' },
        tryIt: false,
      },
      {
        tab: 'Auth',
        slug: 'auth',
        source: openapi('../openapi/auth.yaml'),
        navigation: endpointNavigation('../openapi/auth.yaml', false),
        reference: { split: 'operations' },
        tryIt: false,
      },
      {
        tab: 'Notify',
        slug: 'notify',
        source: markdown({
          root: './notify',
          slugs: 'file',
          groups: [
            { group: 'General', pages: ['overview'] },
            {
              group: 'Email templates',
              pages: ['templates/invitation', 'templates/deletion-scheduled', 'templates/deletion-cancelled', 'templates/account-deleted'],
            },
          ],
        }),
      },
      {
        tab: 'Audit',
        slug: 'audit',
        source: markdown({
          root: './audit',
          slugs: 'file',
          groups: [{ group: 'General', pages: ['overview', { href: '/database-schema#audit-database', label: 'Database schema' }] }],
        }),
      },
      {
        tab: 'KMS',
        slug: 'kms',
        source: markdown({
          root: './kms',
          slugs: 'file',
          groups: [{ group: 'General', pages: ['overview'] }],
        }),
      },
      {
        tab: 'CLI',
        slug: 'cli',
        source: markdown({
          root: './cli',
          slugs: 'file',
          groups: [
            { group: 'General', pages: ['overview'] },
            { group: 'API endpoints', pages: ['endpoints'] },
          ],
        }),
      },
      {
        tab: 'Dashboard',
        slug: 'dashboard',
        source: markdown({
          root: './dashboard',
          slugs: 'file',
          groups: [
            { group: 'General', pages: ['overview'] },
            { group: 'UI Design', pages: ['figma', 'components'] },
          ],
        }),
      },
    ],
  },
});
