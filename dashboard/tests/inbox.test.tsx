import { readFileSync } from 'node:fs'
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { setRouterMock } from './setup'
import { CurrentUserContext } from '../src/components/current-user'
import Topbar from '../src/components/topbar'
import { parseInbox } from '../src/lib/inbox-queries'
import { organizationQueryOptions } from '../src/lib/organization-queries'

const invitation = { id: 'invite-1', orgName: 'acme', role: 'developer', invitedByEmail: 'alex@acme.dev' }
const item = { type: 'invitation', invitation }
const joinedOrganization = { id: 'org-2', name: 'acme', role: 'developer', memberCount: 1 }
const user = { id: 'user-1', email: 'user@example.com', displayName: 'User', agentAutoApply: false, memberships: [] }
const originalFetch = globalThis.fetch
const originalAPI = process.env.VITE_API_URL
const originalAuth = process.env.VITE_AUTH_URL
let browser: Window, root: Root, container: HTMLDivElement, client: QueryClient
let request: ReturnType<typeof mock>, navigate: ReturnType<typeof mock>
let response: () => Promise<Response>

function Organizations() {
  useQuery(organizationQueryOptions(user.id, undefined, () => {}))
  return null
}

beforeEach(() => {
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(browser.HTMLElement.prototype, { hidePopover() {}, getAnimations() { return [] } })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  navigate = mock(() => {})
  setRouterMock(() => '/account/organizations', navigate)
  response = () => Promise.resolve(Response.json([]))
  request = mock((url: string) => url.endsWith('/v0/me/inbox') ? response() : Promise.resolve(Response.json([])))
  globalThis.fetch = request
})
afterEach(async () => {
  await act(() => root.unmount())
  client.clear()
  globalThis.fetch = originalFetch
  if (originalAPI === undefined) delete process.env.VITE_API_URL; else process.env.VITE_API_URL = originalAPI
  if (originalAuth === undefined) delete process.env.VITE_AUTH_URL; else process.env.VITE_AUTH_URL = originalAuth
  await browser.happyDOM.close()
})
async function settle(action?: () => void) { await act(async () => { action?.(); await new Promise((resolve) => setTimeout(resolve, 10)) }) }
async function render() {
  const current = { user, organizations: [], organization: undefined, onSignedOut: () => {} } as never
  await settle(() => root.render(<QueryClientProvider client={client}><CurrentUserContext.Provider value={current}><Organizations /><Topbar agentOpen={false} onAgentToggle={() => {}} /></CurrentUserContext.Provider></QueryClientProvider>))
  await settle()
}
function button(label: string) { return container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`) }
async function open() {
  const menu = container.querySelector<HTMLElement>('.inbox-menu')!
  const event = new browser.Event('beforetoggle')
  Object.defineProperty(event, 'newState', { value: 'open' })
  await settle(() => menu.dispatchEvent(event as unknown as Event))
}
async function selectInvitation() { await settle(() => container.querySelector<HTMLButtonElement>('.inbox-menu-item')!.click()) }

test('parseInbox accepts invitations, skips unknown types, and rejects malformed known items', () => {
  expect(parseInbox([item, { type: 'other' }])).toEqual([item])
  expect(() => parseInbox([{ type: 'invitation', invitation: { ...invitation, role: 'owner' } }])).toThrow()
  expect(() => parseInbox({})).toThrow()
})

test('account-only topbar shows Inbox with empty and error states', async () => {
  await render()
  expect(button('Inbox')).not.toBeNull()
  expect(container.querySelector('.inbox-badge')).toBeNull()
  expect(container.textContent).toContain('No pending items')
  expect(container.querySelector('.inbox-menu > .account-menu-divider')).not.toBeNull()
  response = () => Promise.resolve(new Response(null, { status: 500 }))
  await open()
  expect(container.textContent).toContain("Couldn't load your inbox.")
  expect(container.querySelector('.inbox-menu > .account-menu-divider')).not.toBeNull()
  expect(container.querySelector('.inbox-badge')).toBeNull()
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox')).length).toBe(2)
})

test('badge stays hidden while loading and displays 3 or 9+', async () => {
  response = () => new Promise(() => {})
  await render()
  expect(container.querySelector('.inbox-badge')).toBeNull()
  expect(container.querySelector('.inbox-menu')?.textContent).toBe('Inbox')
  expect(container.querySelector('.inbox-menu .account-menu-divider')).toBeNull()
  await act(async () => { await client.cancelQueries({ queryKey: ['inbox', user.id] }) })
  await settle(() => client.setQueryData(['inbox', user.id], Array.from({ length: 3 }, (_, i) => ({ ...item, invitation: { ...invitation, id: String(i) } }))))
  expect(container.querySelector('.inbox-badge')?.textContent).toBe('3')
  expect(button('Inbox, 3 pending')).not.toBeNull()
  await settle(() => client.setQueryData(['inbox', user.id], Array.from({ length: 10 }, (_, i) => ({ ...item, invitation: { ...invitation, id: String(i) } }))))
  expect(container.querySelector('.inbox-badge')?.textContent).toBe('9+')
})

test('panel shows both role articles and opening refetches', async () => {
  response = () => Promise.resolve(Response.json([item, { type: 'invitation', invitation: { ...invitation, id: 'invite-2', orgName: 'beta', role: 'admin' } }]))
  await render()
  expect(container.textContent).toContain('Join acme')
  expect(container.textContent).toContain('alex@acme.dev invited you as a Developer')
  expect(container.textContent).toContain('alex@acme.dev invited you as an Admin')
  await open()
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox')).length).toBe(2)
})

test('the inbox fits its content up to a maximum height and scrolls below its heading', async () => {
  response = () => Promise.resolve(Response.json(Array.from({ length: 8 }, (_, index) => ({ ...item, invitation: { ...invitation, id: String(index) } }))))
  await render()
  await open()

  const { document } = browser
  const stylesheet = document.createElement('style')
  stylesheet.textContent = readFileSync(new URL('../src/components/dashboard.css', import.meta.url), 'utf8')
  document.head.append(stylesheet)
  const menu = document.querySelector('.inbox-menu')!
  const list = menu.querySelector('.inbox-menu-list')
  expect(list?.querySelectorAll('.inbox-menu-item')).toHaveLength(8)
  expect(menu.querySelector('.inbox-menu-label')?.parentElement).toBe(menu)
  const menuStyle = browser.getComputedStyle(menu)
  expect(menuStyle.getPropertyValue('--inbox-menu-top')).toBe('8px')
  expect(['', 'auto']).toContain(menuStyle.height)
  // The closing panel stays displayed while it fades, so the base rule must own the direction.
  expect(menuStyle.flexDirection).toBe('column')
  expect(menuStyle.maxHeight).toContain('256px')
  expect(menuStyle.maxHeight).toContain('100dvh')
  expect(browser.getComputedStyle(list!).overflowY).toBe('auto')
})

test('opening keeps the badge and rows visible during a background refetch', async () => {
  response = () => Promise.resolve(Response.json([item]))
  await render()
  response = () => new Promise(() => {})
  await open()
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox')).length).toBe(2)
  expect(container.querySelector('.inbox-badge')?.textContent).toBe('1')
  expect(button('Inbox, 1 pending')).not.toBeNull()
  expect(container.querySelector('.inbox-menu-item')?.textContent).toContain('Join acme')
  expect(container.querySelector('.inbox-menu > .account-menu-divider')).not.toBeNull()
})

test('joining posts, refreshes organizations, and navigates', async () => {
  response = () => Promise.resolve(Response.json([item]))
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (url.endsWith('/accept')) { expect(init?.method).toBe('POST'); expect(init?.body).toBeUndefined(); return Promise.resolve(Response.json(joinedOrganization)) }
    if (url.endsWith('/v0/orgs')) return Promise.resolve(Response.json([{ id: 'org-2', name: 'acme', role: 'developer', memberCount: 1 }]))
    return response()
  })
  await render()
  await selectInvitation()
  expect(container.querySelector('dialog')?.textContent).toContain('alex@acme.dev invited you to join acme as a Developer.')
  await settle(() => [...container.querySelectorAll('dialog button')].find((element) => element.textContent === 'Join')!.click())
  expect(request.mock.calls.some(([url]) => url.endsWith('/v0/invitations/invite-1/accept'))).toBe(true)
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/orgs')).length).toBe(2)
  expect(navigate).toHaveBeenCalledWith({ to: '/orgs/$orgId/secrets', params: { orgId: 'org-2' } })
})

for (const refetch of ['fails', 'pending'] as const) {
  test(`joining navigates and caches the organization while the list refetch ${refetch}`, async () => {
    response = () => Promise.resolve(Response.json([item]))
    let organizationRequests = 0
    request.mockImplementation((url: string) => {
      if (url.endsWith('/accept')) return Promise.resolve(Response.json(joinedOrganization))
      if (url.endsWith('/v0/orgs')) {
        organizationRequests++
        if (organizationRequests === 1) return Promise.resolve(Response.json([]))
        return refetch === 'fails' ? Promise.resolve(new Response(null, { status: 500 })) : new Promise(() => {})
      }
      return response()
    })
    await render()
    await selectInvitation()
    await settle(() => [...container.querySelectorAll('dialog button')].find((element) => element.textContent === 'Join')!.click())
    expect(organizationRequests).toBe(2)
    expect(client.getQueryData(['organizations', user.id])).toEqual([joinedOrganization])
    expect(navigate).toHaveBeenCalledWith({ to: '/orgs/$orgId/secrets', params: { orgId: 'org-2' } })
    expect(container.querySelector('dialog')?.open).not.toBe(true)
    expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox')).length).toBe(2)
  })
}

test('joining removes only the accepted invitation before the inbox refresh completes', async () => {
  const other = { ...item, invitation: { ...invitation, id: 'invite-2', orgName: 'beta' } }
  response = () => Promise.resolve(Response.json([item, other]))
  request.mockImplementation((url: string) => {
    if (url.endsWith('/accept')) return Promise.resolve(Response.json(joinedOrganization))
    if (url.endsWith('/v0/orgs')) return Promise.resolve(Response.json([joinedOrganization]))
    return response()
  })
  await render()
  const staleInbox = Promise.withResolvers<Response>()
  response = () => staleInbox.promise
  await open()
  await selectInvitation()
  response = () => new Promise(() => {})
  await settle(() => [...container.querySelectorAll('dialog button')].find((element) => element.textContent === 'Join')!.click())
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox'))).toHaveLength(3)
  expect(client.getQueryData(['inbox', user.id])).toEqual([other])
  await settle(() => staleInbox.resolve(Response.json([item, other])))
  await open()
  expect([...container.querySelectorAll('.inbox-menu-item span:first-child')].map((node) => node.textContent)).toEqual(['Join beta'])
  expect(button('Inbox, 1 pending')).not.toBeNull()
})

for (const [result, acceptResponse, message] of [
  ['connection loss', () => Promise.reject(new TypeError('Connection lost')), 'Could not join this organization. Try again.'],
  ['404', () => Promise.resolve(new Response(null, { status: 404 })), 'This invitation is no longer available.'],
  ['500', () => Promise.resolve(new Response(null, { status: 500 })), 'Could not join this organization. Try again.'],
  ['invalid 200', () => Promise.resolve(Response.json({})), 'Could not join this organization. Try again.'],
] as const) {
  test(`joining refreshes both lists after ${result} without assuming success`, async () => {
    let accepted = false
    request.mockImplementation((url: string) => {
      if (url.endsWith('/accept')) { accepted = true; return acceptResponse() }
      if (url.endsWith('/v0/orgs')) return Promise.resolve(Response.json(accepted ? [joinedOrganization] : []))
      return Promise.resolve(Response.json(accepted ? [] : [item]))
    })
    await render()
    await selectInvitation()
    await settle(() => [...container.querySelectorAll('dialog button')].find((element) => element.textContent === 'Join')!.click())
    expect(container.querySelector('[role="alert"]')?.textContent).toBe(message)
    expect(container.querySelector('dialog')?.open).toBe(true)
    expect(client.getQueryData(['organizations', user.id])).toEqual([joinedOrganization])
    expect(client.getQueryData(['inbox', user.id])).toEqual([])
    expect(navigate).not.toHaveBeenCalled()
  })
}

test('joining shows the 403 error without refreshing either list', async () => {
  response = () => Promise.resolve(Response.json([item]))
  request.mockImplementation((url: string) => url.endsWith('/accept') ? Promise.resolve(Response.json({ error: { message: 'Account is deleting' } }, { status: 403 })) : url.endsWith('/v0/orgs') ? Promise.resolve(Response.json([])) : response())
  await render()
  await selectInvitation()
  await settle(() => [...container.querySelectorAll('dialog button')].find((element) => element.textContent === 'Join')!.click())
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Account is deleting')
  expect(container.querySelector('dialog')?.open).toBe(true)
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/me/inbox'))).toHaveLength(1)
  expect(request.mock.calls.filter(([url]) => url.endsWith('/v0/orgs'))).toHaveLength(1)
})
