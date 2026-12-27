import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { CurrentUserContext } from '../src/components/current-user'
import FolderSecrets from '../src/components/folder-secrets'

let browser: Window
let root: Root
let container: HTMLDivElement
const originalFetch = globalThis.fetch

beforeEach(() => {
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(globalThis, { window: browser, document: browser.document, scrollTo: () => {}, IS_REACT_ACT_ENVIRONMENT: true })
  globalThis.fetch = (async () => Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' }])) as unknown as typeof fetch
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(() => root.unmount())
  globalThis.fetch = originalFetch
  await browser.happyDOM.close()
})

async function renderAt(path: string) {
  const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
  const currentUser = { user: { id: 'user-id' }, organizations: [organization], organization, onSignedOut: () => {} } as never
  const client = new QueryClient()
  const rootRoute = createRootRoute({
    component: () => <CurrentUserContext.Provider value={currentUser}><QueryClientProvider client={client}><Outlet /></QueryClientProvider></CurrentUserContext.Provider>,
  })
  const folder = createRoute({ getParentRoute: () => rootRoute, path: '/orgs/$orgId/secrets/$', component: () => <FolderSecrets folder={folder.useParams()._splat ?? ''} /> })
  const other = createRoute({ getParentRoute: () => rootRoute, path: '/signin', component: () => <p>Sign in</p> })
  const router = createRouter({ routeTree: rootRoute.addChildren([folder, other]), history: createMemoryHistory({ initialEntries: [path] }) })
  await act(async () => { await router.load(); root.render(<RouterProvider router={router} />) })
  await act(settle)
  return router
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 20))
const go = (router: Awaited<ReturnType<typeof renderAt>>, to: string) => act(async () => { void router.navigate({ to }); await settle() })
const press = (text: string) => act(async () => { [...container.querySelectorAll('button')].find((item) => item.textContent === text)!.click(); await settle() })

async function type(value: string) {
  const field = container.querySelector<HTMLInputElement>('.secret-draft input')!
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value')!.set!.call(field, value)
  await act(() => { field.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
}

const dialog = () => [...container.querySelectorAll('dialog')].find((item) => item.querySelector('h2')?.textContent === 'Discard unsaved changes?')

test('leaving with unsaved changes asks first', async () => {
  const router = await renderAt('/orgs/org-1/secrets/production/api')
  await press('Create secret')
  await type('NEW_KEY')
  await go(router, '/orgs/org-1/secrets/staging')
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/production/api')
  expect(dialog()!.open).toBe(true)
  await press('Keep editing')
  expect(dialog()!.open).toBe(false)
  expect(container.querySelector<HTMLInputElement>('.secret-draft input')!.value).toBe('NEW_KEY')
  await go(router, '/orgs/org-1/secrets/staging')
  await act(async () => { [...dialog()!.querySelectorAll('button')].find((item) => item.textContent === 'Discard')!.click(); await settle() })
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/staging')
})

test('leaving without changes, or to sign in, does not ask', async () => {
  const router = await renderAt('/orgs/org-1/secrets/production/api')
  await press('Create secret')
  await go(router, '/orgs/org-1/secrets/staging')
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/staging')
  await type('NEW_KEY')
  await go(router, '/signin')
  expect(router.state.location.pathname).toBe('/signin')
})

test('leaving with only a staged delete asks first', async () => {
  const router = await renderAt('/orgs/org-1/secrets/production/api')
  await act(() => { container.querySelector<HTMLButtonElement>('[aria-label="Delete DATABASE_URL"]')!.click() })
  await go(router, '/orgs/org-1/secrets/staging')
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/production/api')
  expect(dialog()?.open).toBe(true)
})

test('saving a path navigates without asking to discard', async () => {
  globalThis.fetch = (async (_url: string, init?: RequestInit) => init?.method === 'PATCH'
    ? new Response(null, { status: 204 })
    : Response.json([{ folder: 'production/api', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' }])) as unknown as typeof fetch
  const router = await renderAt('/orgs/org-1/secrets/production')
  await press('Create secret')
  await type('web/API_KEY')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }) as never); await settle() })
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/production/web')
  expect(dialog()?.open).not.toBe(true)
})
