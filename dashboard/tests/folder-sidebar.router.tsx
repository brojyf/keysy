// Runs without tests/setup.ts: the router mock there renders plain links, so it cannot show TanStack's active state.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { CurrentUserContext } from '../src/components/current-user'
import FolderSidebar from '../src/components/folder-sidebar'

let browser: Window
let root: Root
let container: HTMLDivElement
const originalFetch = globalThis.fetch

beforeEach(() => {
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  // The router restores scroll with the bare global scrollTo.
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
  expect([...container.querySelectorAll('a')].map((link) => link.textContent)).toEqual(['production', 'api'])
  expect([...container.querySelectorAll('[aria-current="page"]')].map((item) => item.textContent)).toEqual(['api'])
})

test('the open folder stays closed after its name is clicked, though the router navigates again', async () => {
  globalThis.fetch = (async () => Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'] }])) as unknown as typeof fetch
  await renderAt('production')
  const link = container.querySelector('a')!
  await act(async () => { link.click(); await new Promise((resolve) => setTimeout(resolve, 0)) })
  expect(container.querySelector('button')!.getAttribute('aria-expanded')).toBe('false')
})
