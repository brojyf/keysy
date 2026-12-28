import { notifyManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { CurrentUserContext } = await import('../src/components/current-user')
const { default: FolderSidebar } = await import('../src/components/folder-sidebar')

let browser: Window
let root: Root
let container: HTMLDivElement
let client: QueryClient
const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
const apiFolders = [
  { folder: 'analytics', keys: ['SEGMENT_KEY'], updatedAt: '2025-01-01T00:00:00Z' },
  { folder: 'production/api', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' },
  { folder: 'production/shared/resend', keys: ['RESEND_API_KEY'], updatedAt: '2025-01-01T00:00:00Z' },
  { folder: 'staging/api', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' },
]
const deepFolders = ['infra/us-east/k8s/api', 'infra/us-east/k8s/auth/github', 'infra/us-east/k8s/auth/google']
  .map((folder) => ({ folder, keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' }))
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
let request: ReturnType<typeof mock>

beforeEach(() => {
  notifyManager.setScheduler(queueMicrotask)
  process.env.VITE_API_URL = 'https://api.keysy.net'
  request = mock((url: string) => url === 'https://api.keysy.net/v0/orgs/org-1/secrets'
    ? Promise.resolve(Response.json(apiFolders))
    : Promise.reject(new Error(`Unexpected request ${url}`)))
  globalThis.fetch = ((url: string, init?: RequestInit) => request(url, init)) as typeof fetch
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(globalThis, { window: browser, document: browser.document, localStorage: browser.localStorage, IS_REACT_ACT_ENVIRONMENT: true })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  client = new QueryClient()
})

afterEach(async () => {
  await act(() => root.unmount())
  notifyManager.setScheduler((callback) => setTimeout(callback, 0))
  globalThis.fetch = originalFetch
  if (originalAPIURL === undefined) delete process.env.VITE_API_URL
  else process.env.VITE_API_URL = originalAPIURL
  await browser.happyDOM.close()
})

async function renderSidebar(currentPath: string, { role = 'owner' as 'owner' | 'developer', onSignedOut = () => {}, organizationID = 'org-1' } = {}) {
  const current = { ...organization, role, id: organizationID }
  const currentUser = { user, organizations: [current], organization: current, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><FolderSidebar currentPath={currentPath} /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

function rows() {
  return [...container.querySelectorAll<HTMLElement>('.folder-row')].filter((row) => !row.closest('[inert]')).map((row) => {
    const toggle = row.querySelector('button')
    const link = row.querySelector('a')!
    return [row.style.paddingLeft, toggle ? toggle.getAttribute('aria-expanded') : 'leaf', link.textContent, link.getAttribute('href'), link.getAttribute('aria-current')]
  })
}

function toggle(name: string) {
  const button = [...container.querySelectorAll('button')].find((item) => item.getAttribute('aria-label')?.endsWith(` ${name}`))!
  return act(() => { button.click() })
}

test('the root page lists top-level folders collapsed, with a current root row', async () => {
  await renderSidebar('')
  expect(container.querySelector('.account-sidebar-title')?.textContent).toBe('Secrets')
  expect(container.querySelector('nav a')?.textContent).toBe('All folders')
  expect(container.querySelector('nav a')?.getAttribute('aria-current')).toBe('page')
  expect(container.querySelector('nav a')?.getAttribute('href')).toBe('/orgs/org-1/secrets')
  expect(rows()).toEqual([
    ['8px', 'leaf', 'analytics', '/orgs/org-1/secrets/analytics', null],
    ['8px', 'false', 'production', '/orgs/org-1/secrets/production', null],
    ['8px', 'false', 'staging', '/orgs/org-1/secrets/staging', null],
  ])
})

test('the current folder and its parents start expanded, and the current row is marked', async () => {
  await renderSidebar('production/shared')
  expect(link('shared/resend').closest('.folder-row')?.classList.contains('folder-row-current')).toBe(true)
  expect(container.querySelector('nav a')?.getAttribute('aria-current')).toBeNull()
  expect(rows()).toEqual([
    ['8px', 'leaf', 'analytics', '/orgs/org-1/secrets/analytics', null],
    ['8px', 'true', 'production', '/orgs/org-1/secrets/production', null],
    ['20px', 'leaf', 'api', '/orgs/org-1/secrets/production/api', null],
    ['20px', 'leaf', 'shared/resend', '/orgs/org-1/secrets/production/shared/resend', 'location'],
    ['8px', 'false', 'staging', '/orgs/org-1/secrets/staging', null],
  ])
})

test('the chevron expands and collapses a folder without changing the current folder', async () => {
  await renderSidebar('')
  await toggle('staging')
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['leaf', 'analytics'], ['false', 'production'], ['true', 'staging'], ['leaf', 'api']])
  expect(container.querySelector('button[aria-expanded="true"]')?.getAttribute('aria-label')).toBe('Collapse staging')
  await toggle('staging')
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['leaf', 'analytics'], ['false', 'production'], ['false', 'staging']])
})

test('collapsed rows stay, out of reach, until they have animated closed', async () => {
  await renderSidebar('')
  await toggle('staging')
  const children = link('api').closest<HTMLElement>('.folder-children')!
  expect(children.hasAttribute('inert')).toBe(false)
  await toggle('staging')
  expect(children.hasAttribute('inert')).toBe(true)
  expect(children.querySelector('.folder-name')?.textContent).toBe('api')
  await act(() => { children.dispatchEvent(new browser.Event('transitionend', { bubbles: true }) as never) })
  expect(children.querySelector('.folder-name')).toBeNull()
})

test('opening another folder expands its parents and keeps other folders as they were', async () => {
  await renderSidebar('production/api')
  await toggle('staging')
  await toggle('production')
  await renderSidebar('production/shared/resend')
  expect(rows().map(([, state, name, , current]) => [state, name, current])).toEqual([
    ['leaf', 'analytics', null], ['true', 'production', null], ['leaf', 'api', null], ['leaf', 'shared/resend', 'page'],
    ['true', 'staging', null], ['leaf', 'api', null],
  ])
})

test('the tree shows a skeleton while the folders load', async () => {
  request.mockImplementation(() => new Promise<Response>(() => {}))
  await renderSidebar('')
  expect(container.querySelector('[role="status"]')?.textContent).toBe('Loading folders...')
  expect(container.querySelectorAll('.folder-tree-skeleton-row')).toHaveLength(3)
  expect(container.querySelector('nav')).toBeNull()
})

test('a forbidden folder list does not render a tree', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json({ error: { code: 'SECRETS_FORBIDDEN' } }, { status: 403 })))
  await renderSidebar('')
  expect(container.querySelector('nav')).toBeNull()
})

test('a failed folder list does not render a tree', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderSidebar('')
  expect(container.querySelector('nav')).toBeNull()
})

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

test('a role change does not show the folders cached for the old role', async () => {
  await renderSidebar('')
  await act(() => root.render(null))
  let respond!: (response: Response) => void
  request.mockImplementation(() => new Promise<Response>((resolve) => { respond = resolve }))
  await renderSidebar('', { role: 'developer' })
  expect(rows()).toEqual([])
  expect(container.querySelector('[role="status"]')?.textContent).toBe('Loading folders...')
  await act(async () => { respond(new Response(null, { status: 403 })); await settle() })
  expect(container.querySelector('nav')).toBeNull()
})

test('a request abandoned during the session refresh does not sign out', async () => {
  let refresh: ((response: Response) => void) | undefined
  request.mockImplementation((url: string) => url.endsWith('/v0/auth/refresh')
    ? new Promise<Response>((resolve) => { refresh = resolve })
    : Promise.resolve(new Response(null, { status: 401 })))
  const onSignedOut = mock(() => {})
  await renderSidebar('', { onSignedOut })
  await act(() => root.render(null))
  await act(async () => { refresh!(new Response(null, { status: 401 })); await settle() })
  expect(onSignedOut).not.toHaveBeenCalled()
})

const link = (name: string) => [...container.querySelectorAll('a')].find((item) => item.querySelector('.folder-name')?.textContent === name)!
const separator = () => container.querySelector<HTMLElement>('[role="separator"]')!
const sidebarWidth = () => container.querySelector('aside')!.style.getPropertyValue('--sidebar-width')

function cutName(name: string) {
  const label = link(name).querySelector('.folder-name')!
  Object.defineProperties(label, { scrollWidth: { value: 120 }, clientWidth: { value: 64 } })
}

function fire(target: EventTarget, type: string, options: Record<string, unknown> = {}) {
  const Event = type.startsWith('key') ? browser.KeyboardEvent : browser.PointerEvent
  return act(() => { target.dispatchEvent(new Event(type, { bubbles: true, ...options }) as never) })
}

test('a folder with subfolders has a heavier icon than a leaf folder', async () => {
  await renderSidebar('')
  const stroke = (name: string) => Number(link(name).querySelector('svg')!.getAttribute('stroke-width')) * 14 / 24
  expect(stroke('production')).toBeCloseTo(1.5)
  expect(stroke('analytics')).toBeCloseTo(1)
})

test('hovering a cut name shows it in full until the pointer leaves', async () => {
  await renderSidebar('')
  await fire(link('analytics'), 'pointerover')
  expect(container.querySelector('.folder-tooltip')).toBeNull()
  cutName('production')
  await fire(link('production'), 'pointerover')
  expect(container.querySelector('.folder-tooltip')?.textContent).toBe('production')
  await fire(link('production'), 'pointerout', { relatedTarget: document.body })
  expect(container.querySelector('.folder-tooltip')).toBeNull()
})

test('keyboard focus shows a cut name and Escape dismisses it', async () => {
  await renderSidebar('')
  cutName('production')
  await act(() => { link('production').focus() })
  expect(container.querySelector('.folder-tooltip')?.getAttribute('aria-hidden')).toBe('true')
  await fire(document, 'keydown', { key: 'Escape' })
  expect(container.querySelector('.folder-tooltip')).toBeNull()
})

test('arrow keys resize the sidebar within its limits and the width is remembered', async () => {
  await renderSidebar('')
  expect(sidebarWidth()).toBe('')
  await fire(separator(), 'keydown', { key: 'ArrowRight' })
  expect(sidebarWidth()).toBe('256px')
  await fire(separator(), 'keydown', { key: 'End' })
  await fire(separator(), 'keydown', { key: 'ArrowRight' })
  expect(sidebarWidth()).toBe('400px')
  await fire(separator(), 'keydown', { key: 'Home' })
  await fire(separator(), 'keydown', { key: 'ArrowLeft' })
  expect(sidebarWidth()).toBe('180px')
  expect(separator().getAttribute('aria-valuenow')).toBe('180')
  await act(() => root.render(null))
  await renderSidebar('')
  expect(sidebarWidth()).toBe('180px')
})

test('dragging the sidebar edge resizes it', async () => {
  await renderSidebar('')
  let captured = false
  Object.assign(separator(), { setPointerCapture: () => { captured = true }, hasPointerCapture: () => captured })
  await fire(separator(), 'pointermove', { clientX: 300 })
  expect(sidebarWidth()).toBe('')
  await fire(separator(), 'pointerdown', { button: 0 })
  await fire(separator(), 'pointermove', { clientX: 300 })
  expect(sidebarWidth()).toBe('300px')
})

test('clicking the open folder name again closes and opens it; other clicks do not', async () => {
  await renderSidebar('production')
  const state = () => container.querySelector('button[aria-label$=" production"]')!.getAttribute('aria-expanded')
  await fire(link('production'), 'click')
  expect(state()).toBe('false')
  await fire(link('production'), 'click')
  expect(state()).toBe('true')
  await fire(link('production'), 'click', { metaKey: true })
  expect(state()).toBe('true')
  await fire(link('staging'), 'click')
  expect(container.querySelector('button[aria-label$=" staging"]')!.getAttribute('aria-expanded')).toBe('false')
})

test('each nested list draws its guide line under the tip of the parent chevron', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('infra/us-east/k8s')
  const guides = [...container.querySelectorAll<HTMLElement>('.folder-tree')].map((list) => list.style.getPropertyValue('--guide-left'))
  expect(guides).toEqual(['', '15px', '27px'])
})

test('a merged row links to its deepest folder and opens and closes as one row', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('')
  await toggle('infra')
  const merged = () => rows().map(([padding, state, name, href, current]) => [padding, state, name, href, current])
  expect(merged()).toEqual([
    ['8px', 'true', 'infra', '/orgs/org-1/secrets/infra', null],
    ['20px', 'false', 'us-east/k8s', '/orgs/org-1/secrets/infra/us-east/k8s', null],
  ])
  await toggle('us-east/k8s')
  expect(rows().map(([padding, , name]) => [padding, name])).toEqual([['8px', 'infra'], ['20px', 'us-east/k8s'], ['32px', 'api'], ['32px', 'auth']])
  await toggle('us-east/k8s')
  expect(rows().map(([, , name]) => name)).toEqual(['infra', 'us-east/k8s'])
})

test('a current folder inside a merged row opens and marks that row, but the row is not the page', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('infra/us-east')
  expect(rows().map(([, state, name, , current]) => [state, name, current])).toEqual([
    ['true', 'infra', null], ['true', 'us-east/k8s', 'location'], ['leaf', 'api', null], ['false', 'auth', null],
  ])
  expect([...container.querySelectorAll('.folder-row-current .folder-name')].map((name) => name.textContent)).toEqual(['us-east/k8s'])
  expect(container.querySelector('[aria-current="page"]')).toBeNull()
  await fire(link('us-east/k8s'), 'click')
  expect(container.querySelector('button[aria-label$=" us-east/k8s"]')!.getAttribute('aria-expanded')).toBe('true')
})

const pinned = () => [...container.querySelectorAll<HTMLElement>('.folder-pin')].map((pin) => [pin.querySelector('.folder-name')!.textContent, pin.closest('li')!.style.getPropertyValue('--pinned-levels')])

test('only open folders are pinned, at an offset for their visible depth', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('')
  expect(pinned()).toEqual([])
  await renderSidebar('infra/us-east/k8s/auth')
  expect(pinned()).toEqual([['infra', '0'], ['us-east/k8s', '1'], ['auth', '2']])
  await toggle('us-east/k8s')
  expect(pinned().map(([name]) => name)).toEqual(['infra', 'auth'])
})

test('closing a pinned folder keeps its row in place', async () => {
  await renderSidebar('production')
  const nav = container.querySelector<HTMLElement>('nav')!
  const row = link('production')
  const button = container.querySelector<HTMLElement>('button[aria-label$=" production"]')!
  const at = (element: Element, top: number) => { element.getBoundingClientRect = () => ({ top }) as DOMRect }
  at(row.closest('li')!, -200)
  at(row, 80)
  at(button, 80)
  for (const control of [button, row]) {
    nav.scrollTop = 300
    await fire(control, 'click')
    expect(nav.scrollTop).toBe(20)
    await fire(control, 'click')
  }
})

test('the line under a pinned row is covered from outside the fading subfolders', async () => {
  await renderSidebar('production')
  const cover = container.querySelector('.folder-pin-edge')!.nextElementSibling!
  expect(cover.className).toBe('folder-pin-cover')
  expect(cover.nextElementSibling!.classList.contains('folder-children')).toBe(true)
})

test('an open merged row stays open when a new folder splits it', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('')
  await toggle('infra')
  await toggle('us-east/k8s')
  const split = [...deepFolders, { folder: 'infra/us-east/db', keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' }]
  request.mockImplementation(() => Promise.resolve(Response.json(split)))
  await act(async () => { await client.invalidateQueries() })
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['true', 'us-east'], ['leaf', 'db'], ['true', 'k8s'], ['leaf', 'api'], ['false', 'auth']])
})

async function splitMergedRow() {
  const split = [...deepFolders, { folder: 'infra/us-east/db', keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' }]
  request.mockImplementation(() => Promise.resolve(Response.json(split)))
  await act(async () => { await client.invalidateQueries() })
  await act(async () => { await settle() })
}

test('a merged row opened by the URL stays open when a new folder splits it', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('infra/us-east')
  await splitMergedRow()
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['true', 'us-east'], ['leaf', 'db'], ['true', 'k8s'], ['leaf', 'api'], ['false', 'auth']])
})

test('a closed merged row stays closed when a new folder splits it', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('infra/us-east')
  await toggle('us-east/k8s')
  await splitMergedRow()
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['false', 'us-east']])
  await toggle('us-east')
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['true', 'us-east'], ['leaf', 'db'], ['false', 'k8s']])
})

for (const [state, closed] of [['closed', true], ['open', false]] as const) {
  test(`a folder that was ${state} stays ${state} when it merges with its parent`, async () => {
    request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
    await renderSidebar('')
    await splitMergedRow()
    await toggle('infra')
    await toggle('us-east')
    await toggle('k8s')
    if (closed) await toggle('k8s')
    request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
    await act(async () => { await client.invalidateQueries() })
    await act(async () => { await settle() })
    expect(rows().map(([, open, name]) => [open, name])).toEqual([
      ['true', 'infra'], [String(!closed), 'us-east/k8s'], ...(closed ? [] : [['leaf', 'api'], ['false', 'auth']]),
    ])
  })
}

test('a parent stays open and its closed subfolder stays closed after they merge and split again', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await renderSidebar('')
  await splitMergedRow()
  await toggle('infra')
  await toggle('us-east')
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  await act(async () => { await client.invalidateQueries() })
  await act(async () => { await settle() })
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['false', 'us-east/k8s']])
  await splitMergedRow()
  expect(rows().map(([, state, name]) => [state, name])).toEqual([['true', 'infra'], ['true', 'us-east'], ['leaf', 'db'], ['false', 'k8s']])
})

test('a current folder inside a merged row opens that row when the folders are already loaded', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(deepFolders)))
  const opened = [['true', 'infra'], ['true', 'us-east/k8s'], ['leaf', 'api'], ['false', 'auth']]
  await renderSidebar('')
  await renderSidebar('infra/us-east')
  expect(rows().map(([, state, name]) => [state, name])).toEqual(opened)
  await act(() => root.render(null))
  await renderSidebar('infra/us-east')
  expect(rows().map(([, state, name]) => [state, name])).toEqual(opened)
})

test('pinned levels leave room for one ordinary row in a short sidebar', async () => {
  let resize!: (height: number) => void
  const disconnect = mock(() => {})
  Object.assign(browser, { ResizeObserver: class {
    constructor(callback: (entries: unknown[]) => void) { resize = (height) => callback([{ contentRect: { height } }]) }
    observe() {}
    disconnect = disconnect
  } })
  const folders = ['a/b/c/d/e/f/g', 'a/x', 'a/b/x', 'a/b/c/x', 'a/b/c/d/x', 'a/b/c/d/e/x', 'a/b/c/d/e/f/x']
  request.mockImplementation(() => Promise.resolve(Response.json(folders.map((folder) => ({ folder, keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' })))))
  await renderSidebar('a/b/c/d/e/f')
  for (const [height, levels] of [[130, 3], [109, 2], [110, 3], [20, 0], [600, 5]]) {
    await act(() => resize(height))
    expect(pinned()).toHaveLength(levels)
    expect(link('g').closest('li')!.style.getPropertyValue('--pinned-levels')).toBe(String(levels))
  }
  await act(() => root.render(null))
  expect(disconnect).toHaveBeenCalledTimes(1)
})

test('at most five levels are pinned', async () => {
  const folders = ['a/b/c/d/e/f/g', 'a/x', 'a/b/x', 'a/b/c/x', 'a/b/c/d/x', 'a/b/c/d/e/x', 'a/b/c/d/e/f/x']
  request.mockImplementation(() => Promise.resolve(Response.json(folders.map((folder) => ({ folder, keys: ['API_KEY'], updatedAt: '2025-01-01T00:00:00Z' })))))
  await renderSidebar('a/b/c/d/e/f')
  expect(pinned()).toEqual([['a', '0'], ['b', '1'], ['c', '2'], ['d', '3'], ['e', '4']])
  expect(link('g').closest('li')!.style.getPropertyValue('--depth')).toBe('6')
})

const searchInput = () => container.querySelector<HTMLInputElement>('input[aria-label="Search folders and keys"]')!
async function search(value: string) {
  await act(() => { searchInput().value = value; searchInput().dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
}
const results = () => [...container.querySelectorAll<HTMLAnchorElement>('.folder-search-result')]

test('search results stay out of the Tab order, so the box keeps the only focus', async () => {
  await renderSidebar('')
  await search('database')
  expect(results().map((item) => item.getAttribute('tabindex'))).toEqual(['-1', '-1'])
})

test('each search result is one element: the link is the option', async () => {
  await renderSidebar('')
  await search('database')
  expect([...container.querySelectorAll('[role="option"]')].map((option) => option.tagName)).toEqual(['A', 'A'])
})

test('search matches keys, folder names, paths, and parent-only folders without another request', async () => {
  await renderSidebar('')
  await search(' database ')
  expect(results().map((item) => [item.textContent, item.getAttribute('href')])).toEqual([
    ['DATABASE_URLproduction/api', '/orgs/org-1/secrets/production/api'],
    ['DATABASE_URLstaging/api', '/orgs/org-1/secrets/staging/api'],
  ])
  await search('PRODUCTION')
  expect(results().map((item) => item.textContent)).toEqual(['production'])
  await search('production/shared')
  expect(results().map((item) => item.textContent)).toEqual(['sharedproduction', 'resendproduction/shared'])
  await search('not found')
  expect(results()).toHaveLength(0)
  expect(container.querySelector('.folder-search-empty')?.textContent).toBe('No folders or keys found')
  expect(request).toHaveBeenCalledTimes(1)
})

test('clear and Escape restore the tree and retain expanded folders', async () => {
  await renderSidebar('')
  await toggle('staging')
  await search('database')
  expect(container.querySelector('nav')).toBeNull()
  await act(() => { container.querySelector<HTMLButtonElement>('button[aria-label="Clear search"]')!.click() })
  expect(rows().some(([, state, name]) => state === 'true' && name === 'staging')).toBe(true)
  expect(document.activeElement).toBe(searchInput())
  await search('database')
  await fire(searchInput(), 'keydown', { key: 'Escape', isComposing: true })
  expect(searchInput().value).toBe('database')
  await fire(searchInput(), 'keydown', { key: 'Escape' })
  expect(rows().some(([, state, name]) => state === 'true' && name === 'staging')).toBe(true)
  expect(document.activeElement).toBe(searchInput())
})

test('leaving a search restores the tree scroll position, but not in another organization', async () => {
  await renderSidebar('')
  const nav = () => container.querySelector<HTMLElement>('nav')!
  nav().scrollTop = 500
  nav().scrollLeft = 30
  await search('database')
  await act(() => { container.querySelector<HTMLButtonElement>('button[aria-label="Clear search"]')!.click() })
  expect([nav().scrollTop, nav().scrollLeft]).toEqual([500, 30])
  await search('database')
  await fire(searchInput(), 'keydown', { key: 'Escape' })
  expect([nav().scrollTop, nav().scrollLeft]).toEqual([500, 30])
  request.mockImplementation(() => Promise.resolve(Response.json(apiFolders)))
  await renderSidebar('', { organizationID: 'org-2' })
  expect([nav().scrollTop, nav().scrollLeft]).toEqual([0, 0])
})

test('arrows select results, Enter opens the active link, and a changed query resets selection', async () => {
  await renderSidebar('')
  await search('database')
  expect(container.querySelector('[role="option"][aria-selected="true"]')?.textContent).toBe('DATABASE_URLproduction/api')
  await fire(searchInput(), 'keydown', { key: 'ArrowDown' })
  expect(container.querySelector('[role="option"][aria-selected="true"]')?.textContent).toBe('DATABASE_URLstaging/api')
  expect(searchInput().getAttribute('aria-activedescendant')).toBe(container.querySelector('[role="option"][aria-selected="true"]')?.id)
  await fire(searchInput(), 'keydown', { key: 'ArrowUp' })
  expect(container.querySelector('[role="option"][aria-selected="true"]')?.textContent).toBe('DATABASE_URLproduction/api')
  await fire(searchInput(), 'keydown', { key: 'ArrowDown', isComposing: true })
  expect(container.querySelector('[role="option"][aria-selected="true"]')?.textContent).toBe('DATABASE_URLproduction/api')
  await fire(searchInput(), 'keydown', { key: 'ArrowDown' })
  const click = mock(() => {})
  results()[1].addEventListener('click', click)
  await fire(searchInput(), 'keydown', { key: 'Enter', isComposing: true })
  expect(click).not.toHaveBeenCalled()
  await fire(searchInput(), 'keydown', { key: 'Enter' })
  expect(click).toHaveBeenCalledTimes(1)
  expect(searchInput().value).toBe('database')
  await search('api')
  expect(container.querySelector('[role="option"][aria-selected="true"]')).toBe(container.querySelector('[role="option"]'))
})

test('search is hidden when folders fail to load', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderSidebar('')
  expect(container.querySelector('input[aria-label="Search folders and keys"]')).toBeNull()
})


test('switching organizations clears the search', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(apiFolders)))
  await renderSidebar('')
  await search('database')
  await renderSidebar('', { organizationID: 'org-2' })
  expect(searchInput().value).toBe('')
  expect(container.querySelector('nav')).not.toBeNull()
})
