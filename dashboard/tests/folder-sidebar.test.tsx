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
  { folder: 'analytics', keys: ['SEGMENT_KEY'] },
  { folder: 'production/api', keys: ['DATABASE_URL'] },
  { folder: 'production/shared/resend', keys: ['RESEND_API_KEY'] },
  { folder: 'staging/api', keys: ['DATABASE_URL'] },
]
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

async function renderSidebar(currentPath: string, { role = 'owner' as 'owner' | 'developer', onSignedOut = () => {} } = {}) {
  const current = { ...organization, role }
  const currentUser = { user, organizations: [current], organization: current, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><FolderSidebar currentPath={currentPath} /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

// Each visible row: indent, toggle state, name, link, and whether it is the current folder.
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

test('the root page lists top-level folders collapsed, with no root row', async () => {
  await renderSidebar('')
  expect(container.querySelector('.account-sidebar-title')?.textContent).toBe('Secrets')
  expect(rows()).toEqual([
    ['8px', 'leaf', 'analytics', '/orgs/org-1/secrets/analytics', null],
    ['8px', 'false', 'production', '/orgs/org-1/secrets/production', null],
    ['8px', 'false', 'staging', '/orgs/org-1/secrets/staging', null],
  ])
})

test('the current folder and its parents start expanded, and the current row is marked', async () => {
  await renderSidebar('production/shared')
  expect(rows()).toEqual([
    ['8px', 'leaf', 'analytics', '/orgs/org-1/secrets/analytics', null],
    ['8px', 'true', 'production', '/orgs/org-1/secrets/production', null],
    ['20px', 'leaf', 'api', '/orgs/org-1/secrets/production/api', null],
    ['20px', 'true', 'shared', '/orgs/org-1/secrets/production/shared', 'page'],
    ['32px', 'leaf', 'resend', '/orgs/org-1/secrets/production/shared/resend', null],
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
    ['leaf', 'analytics', null], ['true', 'production', null], ['leaf', 'api', null], ['true', 'shared', null], ['leaf', 'resend', 'page'],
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

test('a Developer sees why the tree is empty', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json({ error: { code: 'SECRETS_FORBIDDEN' } }, { status: 403 })))
  await renderSidebar('')
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Only the Owner and Admins can see secrets.')
})

test('a failed load asks for a refresh', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderSidebar('')
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not load folders. Refresh the page to try again.')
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
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Only the Owner and Admins can see secrets.')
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
  // lucide scales the stroke to its 24px view box; this is the stroke in screen pixels.
  const stroke = (name: string) => Number(link(name).querySelector('svg')!.getAttribute('stroke-width')) * 14 / 24
  // The rail icons are 1.5px, so no folder icon is heavier than the navigation.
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
  // Another folder's name only navigates there.
  await fire(link('staging'), 'click')
  expect(container.querySelector('button[aria-label$=" staging"]')!.getAttribute('aria-expanded')).toBe('false')
})

test('each nested list draws its guide line under the tip of the parent chevron', async () => {
  await renderSidebar('production/shared')
  // Parent padding (8 + 12 per level) plus half of the 14px chevron, where its tip points down.
  const guides = [...container.querySelectorAll<HTMLElement>('.folder-tree')].map((list) => list.style.getPropertyValue('--guide-left'))
  expect(guides).toEqual(['', '15px', '27px'])
})
