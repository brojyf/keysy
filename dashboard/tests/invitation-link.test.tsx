import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRouter } from '@tanstack/react-router'
import { routeTree } from '../src/routeTree.gen'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { setRouterMock } from './setup'
import { CurrentUserContext } from '../src/components/current-user'
import InvitationLinkDialog from '../src/components/invitation-link-dialog'
import { Route } from '../src/routes/invitations.$invitationId'

const key = 'keysy-invitation-link'
const invitation = { id: 'invite-1', orgName: 'acme', role: 'developer', invitedByEmail: 'sender@example.com' }
const user = { id: 'user-1', email: 'user@example.com', displayName: 'User', agentAutoApply: false, memberships: [] }
const originalFetch = globalThis.fetch
const originalAPI = process.env.VITE_API_URL
const originalAuth = process.env.VITE_AUTH_URL
let browser: Window, root: Root, container: HTMLDivElement, client: QueryClient
let request: ReturnType<typeof mock>, onSignedOut: ReturnType<typeof mock>

beforeEach(() => {
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(browser.HTMLElement.prototype, { getAnimations() { return [] } })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  onSignedOut = mock(() => {})
  setRouterMock(() => '/', mock(() => {}))
  request = mock(() => Promise.resolve(Response.json(invitation)))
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
async function render(id: string | null = 'invite-1') {
  if (id) browser.sessionStorage.setItem(key, id)
  const current = { user, organizations: [], organization: undefined, onSignedOut } as never
  await settle(() => root.render(<QueryClientProvider client={client}><CurrentUserContext.Provider value={current}><InvitationLinkDialog /></CurrentUserContext.Provider></QueryClientProvider>))
  await settle()
}
function button(label: string) { return [...container.querySelectorAll('button')].find((element) => element.textContent === label)! }

test('route stores the invitation and redirects to the landing page', () => {
  try {
    Route.options.beforeLoad!({ params: { invitationId: 'invite-1' } } as never)
    throw new Error('Expected a redirect')
  } catch (error) {
    expect((error as { options: object }).options).toMatchObject({ to: '/', replace: true })
  }
  expect(browser.sessionStorage.getItem(key)).toBe('invite-1')
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: ['/'] }) })
  expect(router.matchRoutes('/invitations/invite-1').at(-1)?.routeId).toBe('/invitations/$invitationId')
})

test('valid invitation opens the join dialog and consumes the id', async () => {
  await render()
  expect(container.querySelector('dialog')?.open).toBe(true)
  expect(container.textContent).toContain('Join acme')
  expect(container.textContent).toContain('sender@example.com invited you to join acme as a Developer.')
  expect(browser.sessionStorage.getItem(key)).toBeNull()
  expect(request.mock.calls[0][0]).toBe('https://api.keysy.net/v0/invitations/invite-1')
})

for (const success of [true, false]) {
  test(`wrong account sign out ${success ? 'succeeds' : 'fails'}`, async () => {
    request.mockImplementation((url: string) => url.endsWith('/logout')
      ? Promise.resolve(new Response(null, { status: success ? 204 : 500 }))
      : Promise.resolve(Response.json({ error: { code: 'INVITATION_ACCOUNT_MISMATCH', email: 'invited@example.com' } }, { status: 403 })))
    await render()
    expect(container.textContent).toContain('You are signed in as user@example.com.')
    expect(container.textContent).not.toContain('invited@example.com')
    await settle(() => button('Sign out').click())
    expect(request.mock.calls.some(([url]) => url.endsWith('/v0/auth/logout'))).toBe(true)
    expect(browser.sessionStorage.getItem(key)).toBe(success ? 'invite-1' : null)
    expect(onSignedOut.mock.calls.length).toBe(success ? 1 : 0)
    if (!success) {
      expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not sign out. Try again.')
      expect(container.querySelector('dialog')?.open).toBe(true)
    }
  })
}

for (const status of [400, 404]) test(`${status} invalid invitation has only a close button`, async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status })))
  await render()
  expect(container.textContent).toContain('This invitation is no longer valid. Ask the person who invited you to send a new one.')
  expect([...container.querySelectorAll('button')].map((item) => item.textContent)).toEqual(['Close'])
})

test('expired session restores the id and signs out', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await render()
  expect(browser.sessionStorage.getItem(key)).toBe('invite-1')
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

for (const [name, response, message, requestId] of [
  ['server error', () => Promise.resolve(new Response(null, { status: 500, headers: { 'X-Request-ID': 'req-1' } })), "Keysy couldn't load this invitation. Try again in a moment.", 'req-1'],
  ['network error', () => Promise.reject(new TypeError('Network error')), "Couldn't reach Keysy. Check your connection and try again.", null],
  ['malformed invitation', () => Promise.resolve(Response.json({ ...invitation, role: 'owner' })), "Keysy couldn't load this invitation. Try again in a moment.", null],
  ['invalid JSON', () => Promise.resolve(new Response('{', { status: 200 })), "Keysy couldn't load this invitation. Try again in a moment.", null],
  ['other forbidden error', () => Promise.resolve(Response.json({ error: { code: 'OTHER' } }, { status: 403 })), "Keysy couldn't load this invitation. Try again in a moment.", null],
  ['session refresh failure', (url: string) => Promise.resolve(url.endsWith('/v0/auth/refresh')
    ? new Response(null, { status: 503, headers: { 'X-Request-ID': 'req-2' } })
    : new Response(null, { status: 401 })), "Keysy couldn't load this invitation. Try again in a moment.", 'req-2'],
] as const) {
  test(`${name} opens the load failure dialog`, async () => {
    request.mockImplementation(response)
    await render()
    expect(container.querySelector('dialog')?.open).toBe(true)
    expect(container.textContent).toContain("Couldn't load invitation")
    expect(container.textContent).toContain(message)
    expect(container.querySelector('.save-failed-request-id code')?.textContent ?? null).toBe(requestId)
    expect(container.textContent?.includes('Request ID')).toBe(!!requestId)
  })
}

test('retry loads the same invitation and opens the join dialog', async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 500 })))
  await render()
  await settle(() => button('Retry').click())
  await settle()
  expect(request.mock.calls.map(([url]) => url)).toEqual([
    'https://api.keysy.net/v0/invitations/invite-1',
    'https://api.keysy.net/v0/invitations/invite-1',
  ])
  expect(container.querySelector('dialog')?.open).toBe(true)
  expect(container.textContent).toContain('Join acme')
})

test('a fast retry failure keeps the load failure dialog open', async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 500 })))
    .mockImplementationOnce(() => Promise.reject(new TypeError('Network error')))
  await render()
  const failureDialog = container.querySelector('dialog')!
  // Browsers fire close in a later task; happy-dom fires it inside close().
  failureDialog.close = () => {
    failureDialog.removeAttribute('open')
    setTimeout(() => failureDialog.dispatchEvent(new browser.Event('close')))
  }
  await settle(() => button('Retry').click())
  await settle()
  expect(request).toHaveBeenCalledTimes(2)
  expect(container.querySelector('dialog')?.open).toBe(true)
  expect(container.textContent).toContain("Couldn't reach Keysy. Check your connection and try again.")
})

test('no stored id makes no request', async () => {
  await render(null)
  expect(request).not.toHaveBeenCalled()
})

test('unmount aborts the invitation request', async () => {
  let signal: AbortSignal | null | undefined
  request.mockImplementation((_url: string, init: RequestInit) => { signal = init.signal; return new Promise(() => {}) })
  await render()
  expect(signal?.aborted).toBe(false)
  await act(() => root.unmount())
  expect(signal?.aborted).toBe(true)
})

test('sign out cannot be dismissed while pending', async () => {
  let finishLogout = (_response: Response) => {}
  request.mockImplementation((url: string) => url.endsWith('/logout') ? new Promise((resolve) => { finishLogout = resolve })
    : Promise.resolve(Response.json({ error: { code: 'INVITATION_ACCOUNT_MISMATCH' } }, { status: 403 })))
  await render()
  try {
    await settle(() => button('Sign out').click())
    expect(button('Signing out...').disabled).toBe(true)
    expect(button('Cancel').disabled).toBe(true)
    expect(browser.sessionStorage.getItem(key)).toBe('invite-1')
  } finally {
    // A pending logout keeps shared session state that blocks refreshes in later tests.
    await settle(() => finishLogout(new Response(null, { status: 500 })))
  }
})
