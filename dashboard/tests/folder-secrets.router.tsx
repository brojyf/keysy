import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { CurrentUserContext } from '../src/components/current-user'
import FolderSecrets from '../src/components/folder-secrets'
import Rail from '../src/components/rail'
import { Route as auditRoute } from '../src/routes/orgs/$orgId/audit-log'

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

async function renderAt(path: string, client = new QueryClient()) {
  const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
  const currentUser = { user: { id: 'user-id' }, organizations: [organization], organization, onSignedOut: () => {} } as never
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
const submit = () => act(async () => { container.querySelector('form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }) as never); await settle() })

function pressDelete(key: string) {
  const menu = container.querySelector<HTMLDivElement>(`#secret-menu-${key}`)!
  menu.hidePopover = () => {}
  ;[...menu.querySelectorAll('button')].find((item) => item.textContent === 'Delete')!.click()
}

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
  await press('Create secret')
  await type('NEW_KEY')
  await go(router, '/signin')
  expect(router.state.location.pathname).toBe('/signin')
})

test('leaving with only a staged delete asks first', async () => {
  const router = await renderAt('/orgs/org-1/secrets/production/api')
  await act(() => { pressDelete('DATABASE_URL') })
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
  await submit()
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/production/web')
  expect(dialog()?.open).not.toBe(true)
})

test.each([['before departure commits'], ['after departure commits'], ['after returning']])('a path save updates metadata %s without redirecting', async (completion) => {
  const patch = Promise.withResolvers<Response>()
  const refresh = Promise.withResolvers<Response>()
  const departure = Promise.withResolvers<boolean>()
  const list = globalThis.fetch
  let saved = false
  const requests: RequestInit[] = []
  let refreshes = 0
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') { requests.push(init); return patch.promise }
    if (!saved) return list(url, init)
    refreshes++
    return refresh.promise
  }) as unknown as typeof fetch
  const client = new QueryClient()
  const production = '/orgs/org-1/secrets/production'
  const staging = '/orgs/org-1/secrets/staging'
  const router = await renderAt(production, client)
  await press('Create secret')
  await type('web/API_KEY')
  const value = container.querySelector<HTMLTextAreaElement>('.secret-draft textarea')!
  value.value = 'draft-secret-value'
  await act(() => { value.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
  await submit()
  expect(requests.map(({ body }) => JSON.parse(body as string))).toEqual([{ folder: 'production/web', changes: [{ key: 'API_KEY', value: 'draft-secret-value' }] }])
  const pendingDeparture = completion === 'before departure commits'
  const returnToOrigin = completion === 'after returning'
  const unblock = pendingDeparture ? router.history.block({
    blockerFn: ({ nextLocation }) => nextLocation.pathname === staging ? departure.promise : false,
    enableBeforeUnload: false,
  }) : undefined
  await go(router, staging)
  expect(router.state.location.pathname).toBe(production)
  const warning = container.querySelector<HTMLDialogElement>('dialog[open]')!
  const confirm = warning.querySelectorAll('button')[1]
  await act(async () => { confirm.click(); await settle() })
  expect(router.state.location.pathname).toBe(pendingDeparture ? production : staging)
  if (returnToOrigin) await go(router, production)
  expect(requests[0].signal?.aborted).toBe(false)

  try {
    await act(async () => { saved = true; patch.resolve(new Response(null, { status: 204 })); await settle() })
    const cached = client.getQueryData(['secret-folders', 'user-id', 'org-1', 'owner'])
    expect(cached).toContainEqual({ folder: 'production/web', keys: ['API_KEY'], updatedAt: expect.any(String) })
    expect(JSON.stringify(cached)).not.toContain('draft-secret-value')
    expect(refreshes).toBe(1)
    expect(router.state.location.pathname).toBe(pendingDeparture || returnToOrigin ? production : staging)
  } finally {
    const folders = await (await list('')).json() as object[]
    await act(async () => {
      departure.resolve(false)
      refresh.resolve(Response.json([...folders, { folder: 'production/web', keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' }]))
      await settle()
    })
    unblock?.()
  }
  expect(router.state.location.pathname).toBe(returnToOrigin ? production : staging)
})

test.each([['after Stay', true], ['with the dialog open', false]])('an active path save navigates on completion %s', async (_, stay) => {
  const patch = Promise.withResolvers<Response>()
  const list = globalThis.fetch
  globalThis.fetch = (async (url: string, init?: RequestInit) => init?.method === 'PATCH' ? patch.promise : list(url, init)) as unknown as typeof fetch
  const production = '/orgs/org-1/secrets/production'
  const router = await renderAt(production)
  await press('Create secret')
  await type('web/API_KEY')
  await submit()
  await go(router, '/orgs/org-1/secrets/staging')
  expect(router.state.location.pathname).toBe(production)
  const warning = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(warning.querySelector('h2')?.textContent).toBe('Leave while saving?')
  expect(warning.querySelector('p')?.textContent).toBe('Your changes are being saved. Leaving will not cancel the request.')
  expect(warning.querySelector('p')?.id).toBe(warning.getAttribute('aria-describedby') ?? undefined)
  expect([...warning.querySelectorAll('button')].map((button) => button.textContent)).toEqual(['Stay', 'Leave'])
  if (stay) {
    await press('Stay')
    expect(warning.open).toBe(false)
    expect(router.state.location.pathname).toBe(production)
  }
  await act(async () => { patch.resolve(new Response(null, { status: 204 })); await settle() })
  expect(router.state.location.pathname).toBe(`${production}/web`)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('a save in the current folder closes its pending leave dialog', async () => {
  const patch = Promise.withResolvers<Response>()
  const list = globalThis.fetch
  globalThis.fetch = (async (url: string, init?: RequestInit) => init?.method === 'PATCH' ? patch.promise : list(url, init)) as unknown as typeof fetch
  const folder = '/orgs/org-1/secrets/production/api'
  const staging = '/orgs/org-1/secrets/staging'
  const router = await renderAt(folder)
  await press('Create secret')
  await type('NEW_KEY')
  await submit()
  await go(router, staging)
  expect(container.querySelector('dialog[open] h2')?.textContent).toBe('Leave while saving?')
  await act(async () => { patch.resolve(new Response(null, { status: 204 })); await settle() })
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(router.state.location.pathname).toBe(folder)
  await go(router, staging)
  expect(router.state.location.pathname).toBe(staging)
})

test('folder menus link to the audit log and preserve the draft warning', async () => {
  const router = await renderAt('/orgs/org-1/secrets/production/api')
  const menu = container.querySelector<HTMLDivElement>('#folder-menu')!
  let closed = false
  menu.hidePopover = () => { closed = true }
  expect(container.querySelector('[aria-label="More actions for production/api"]')).not.toBeNull()
  const link = menu.querySelector<HTMLAnchorElement>('a')!
  expect(link.getAttribute('href')).toBe('/orgs/org-1/audit-log?q=production%2Fapi')
  await press('Create secret')
  await type('NEW_KEY')
  await act(async () => { link.click(); await settle() })
  expect(closed).toBe(true)
  expect(router.state.location.pathname).toBe('/orgs/org-1/secrets/production/api')
  expect(dialog()?.open).toBe(true)
})

test('the folder menu appears for folder lists and not the root', async () => {
  await renderAt('/orgs/org-1/secrets/production')
  expect(container.querySelector('[aria-label="More actions for production"]')).not.toBeNull()
  await act(() => root.unmount())
  root = createRoot(container)
  await renderAt('/orgs/org-1/secrets/')
  expect(container.querySelector('[popovertarget="folder-menu"]')).toBeNull()
})

test('audit route initializes and resets search when the rail link is used', async () => {
  const requests: URL[] = []
  globalThis.fetch = (async (url: string) => { requests.push(new URL(url)); return Response.json({ events: [], total: 0, totalCapped: false, nextCursor: null }) }) as unknown as typeof fetch
  const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
  const currentUser = { user: { id: 'user-id' }, organizations: [organization], organization, onSignedOut: () => {} } as never
  const client = new QueryClient()
  const rootRoute = createRootRoute({ component: () => <CurrentUserContext.Provider value={currentUser}><QueryClientProvider client={client}><Rail displayName="User" email="" onSignOutRequest={() => {}} /><Outlet /></QueryClientProvider></CurrentUserContext.Provider> })
  const audit = createRoute({ getParentRoute: () => rootRoute, path: '/orgs/$orgId/audit-log', validateSearch: auditRoute.options.validateSearch, component: auditRoute.options.component })
  const router = createRouter({ routeTree: rootRoute.addChildren([audit]), history: createMemoryHistory({ initialEntries: ['/orgs/org-1/audit-log?q=production%2Fapi'] }) })
  await act(async () => { await router.load(); root.render(<RouterProvider router={router} />); await settle() })
  expect(container.querySelector<HTMLInputElement>('[aria-label="Search audit log"]')?.value).toBe('production/api')
  expect(requests[0].searchParams.get('q')).toBe('production/api')
  await act(async () => { container.querySelector<HTMLAnchorElement>('nav [aria-label="Audit log"]')!.click(); await settle() })
  expect(router.state.location.searchStr).toBe('')
  expect(container.querySelector<HTMLInputElement>('[aria-label="Search audit log"]')?.value).toBe('')
  expect(requests.at(-1)?.searchParams.has('q')).toBe(false)
  await act(async () => { await router.navigate({ to: '/orgs/org-1/audit-log', search: { q: 'staging' } }); await settle() })
  expect(container.querySelector<HTMLInputElement>('[aria-label="Search audit log"]')?.value).toBe('staging')
  expect(requests.at(-1)?.searchParams.get('q')).toBe('staging')
  await act(async () => { await router.navigate({ to: '/orgs/org-1/audit-log', search: { q: '\u0001' } }); await settle() })
  expect(container.querySelector<HTMLInputElement>('[aria-label="Search audit log"]')?.value).toBe('')
  expect(requests.at(-1)?.searchParams.has('q')).toBe(false)
})
