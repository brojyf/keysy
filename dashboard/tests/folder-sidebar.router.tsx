import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider, useParams } from '@tanstack/react-router'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { CurrentUserContext } from '../src/components/current-user'
import FolderSidebar from '../src/components/folder-sidebar'
import FolderSecrets from '../src/components/folder-secrets'
import SecretsPage from '../src/pages/secrets'

let browser: Window
let root: Root
let container: HTMLDivElement
const originalFetch = globalThis.fetch

beforeEach(() => {
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(globalThis, { window: browser, document: browser.document, scrollTo: () => {}, IS_REACT_ACT_ENVIRONMENT: true })
  globalThis.fetch = (async () => Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'] }])) as unknown as typeof fetch
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(() => root.unmount())
  globalThis.fetch = originalFetch
  await browser.happyDOM.close()
})

async function renderAt(currentPath: string) {
  const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
  const currentUser = { user: { id: 'user-id' }, organizations: [organization], organization, onSignedOut: () => {} } as never
  const rootRoute = createRootRoute({
    component: () => (
      <CurrentUserContext.Provider value={currentUser}>
        <QueryClientProvider client={new QueryClient()}><FolderSidebar currentPath={currentPath} /></QueryClientProvider>
      </CurrentUserContext.Provider>
    ),
  })
  const folder = createRoute({ getParentRoute: () => rootRoute, path: '/orgs/$orgId/secrets/$' })
  const router = createRouter({ routeTree: rootRoute.addChildren([folder]), history: createMemoryHistory({ initialEntries: [`/orgs/org-1/secrets/${currentPath}`] }) })
  await act(async () => { await router.load(); root.render(<RouterProvider router={router} />) })
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

test('only the open folder is marked current when a parent folder link matches by prefix', async () => {
  await renderAt('production/api')
  expect([...container.querySelectorAll('a')].map((link) => link.textContent)).toEqual(['All folders', 'production', 'api'])
  expect([...container.querySelectorAll('[aria-current="page"]')].map((item) => item.textContent)).toEqual(['api'])
})

test('the open folder stays closed after its name is clicked, though the router navigates again', async () => {
  globalThis.fetch = (async () => Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'] }])) as unknown as typeof fetch
  await renderAt('production')
  const link = container.querySelector<HTMLAnchorElement>('.folder-link')!
  await act(async () => { link.click(); await new Promise((resolve) => setTimeout(resolve, 0)) })
  expect(container.querySelector('button')!.getAttribute('aria-expanded')).toBe('false')
})

async function renderSecrets(path: string) {
  const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
  const currentUser = { user: { id: 'user-id' }, organizations: [organization], organization, onSignedOut: () => {} } as never
  const client = new QueryClient()
  const rootRoute = createRootRoute({
    component: () => <CurrentUserContext.Provider value={currentUser}><QueryClientProvider client={client}><SecretsPage /></QueryClientProvider></CurrentUserContext.Provider>,
  })
  const folder = createRoute({ getParentRoute: () => rootRoute, path: '/orgs/$orgId/secrets/$', component: function FolderPage() {
    const path = useParams({ strict: false })._splat
    return path ? <FolderSecrets folder={path} /> : null
  } })
  const router = createRouter({ routeTree: rootRoute.addChildren([folder]), history: createMemoryHistory({ initialEntries: [`/orgs/org-1/secrets/${path}`] }) })
  await act(async () => { await router.load(); root.render(<RouterProvider router={router} />) })
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

test('an empty folder list at the root shows the empty state', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return Response.json([]) }) as unknown as typeof fetch
  await renderSecrets('')
  expect(container.querySelector('h1')?.textContent).toBe('Secrets')
  expect(container.querySelector('h2')?.textContent).toBe('No secrets yet')
  expect(container.querySelector('.secrets-empty')?.textContent).toBe('No secrets yetCreate secret')
  expect(container.querySelector('header button')).toBeNull()
  await act(() => { [...container.querySelectorAll('button')].find((button) => button.textContent === 'Create secret')!.click() })
  expect(container.querySelector('dialog')?.open).toBe(true)
  expect(container.querySelector('.account-sidebar')).toBeNull()
  expect(container.querySelector('table')).toBeNull()
  expect(requests).toBe(1)
})

test('a nonempty folder list at the root keeps the sidebar', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return Response.json([{ folder: 'production', keys: ['API_KEY'] }]) }) as unknown as typeof fetch
  await renderSecrets('')
  expect(container.querySelector('.account-sidebar')).not.toBeNull()
  expect(container.textContent).not.toContain('No secrets yet')
  expect(requests).toBe(1)
})

test('a pending folder list at the root keeps the sidebar', async () => {
  let requests = 0
  globalThis.fetch = (() => { requests++; return new Promise(() => {}) }) as unknown as typeof fetch
  await renderSecrets('')
  expect(container.querySelector('.account-sidebar')).not.toBeNull()
  expect(container.textContent).not.toContain('No secrets yet')
  expect(requests).toBe(1)
})

test('a forbidden folder list at the root keeps the sidebar', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return new Response(null, { status: 403 }) }) as unknown as typeof fetch
  await renderSecrets('')
  expect(container.querySelector('.account-sidebar')).not.toBeNull()
  expect(container.textContent).toContain('Only the Owner and Admins can see secrets.')
  expect(container.textContent).not.toContain('No secrets yet')
  expect(requests).toBe(1)
})

test('an empty folder list at a folder URL keeps the sidebar', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return Response.json([]) }) as unknown as typeof fetch
  await renderSecrets('production')
  expect(container.querySelector('.account-sidebar')).not.toBeNull()
  expect(container.textContent).not.toContain('No secrets yet')
  expect(requests).toBe(1)
})

test('search navigation keeps the query and uses the shared folder request', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'] }, { folder: 'staging/api', keys: ['DATABASE_URL'] }]) }) as unknown as typeof fetch
  await renderSecrets('')
  const input = container.querySelector<HTMLInputElement>('input[aria-label="Search folders and keys"]')!
  await act(() => { input.value = 'database'; input.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
  expect(requests).toBe(1)
  await act(async () => { input.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }) as never); await Promise.resolve() })
  await act(async () => { input.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Enter', bubbles: true }) as never); await new Promise((resolve) => setTimeout(resolve, 0)) })
  expect(container.querySelector<HTMLInputElement>('input[aria-label="Search folders and keys"]')?.value).toBe('database')
  expect(container.querySelector('input')?.getAttribute('aria-activedescendant')).toBe(container.querySelectorAll('[role="option"]')[1].id)
  expect(container.querySelector('.account-page')?.textContent).toContain('DATABASE_URL')
  expect(container.querySelector('.account-page')?.textContent).toContain('staging')
  expect(requests).toBe(2)
  await act(() => { container.querySelector<HTMLButtonElement>('button[aria-label="Clear search"]')!.click() })
  expect(container.querySelector('button[aria-label="Collapse staging"]')).not.toBeNull()
})


test('opening a folder from the tree uses the existing folder page request', async () => {
  let requests = 0
  globalThis.fetch = (async () => { requests++; return Response.json([{ folder: 'production', keys: ['DATABASE_URL'] }]) }) as unknown as typeof fetch
  await renderSecrets('')
  await act(async () => { container.querySelector<HTMLAnchorElement>('.folder-link')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)) })
  expect(requests).toBe(2)
})
