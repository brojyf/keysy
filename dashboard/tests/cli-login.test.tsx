import { createMemoryHistory, createRouter } from '@tanstack/react-router'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, jest, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { setRouterMock } from './setup'
import CLILogin from '../src/components/cli-login'
import SessionGate from '../src/components/session-gate'
import { routeTree } from '../src/routeTree.gen'
import { Route as landingRoute } from '../src/routes/index'

const key = 'keysy-cli-login'
const challenge = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM'
const user = { id: 'user-1', email: 'sam@acme.dev', displayName: 'Sam', agentAutoApply: false, memberships: [] }
const originalFetch = globalThis.fetch
const originalAPI = process.env.VITE_API_URL
const originalAuth = process.env.VITE_AUTH_URL
let browser: Window, root: Root, container: HTMLDivElement
let signedIn: boolean
let navigate: ReturnType<typeof mock>, authorize: ReturnType<typeof mock>, writeText: ReturnType<typeof mock>

beforeEach(() => {
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  browser = new Window({ url: 'https://dashboard.keysy.net/cli' })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
  writeText = mock(() => Promise.resolve())
  Object.defineProperty(browser.navigator, 'clipboard', { configurable: true, value: { writeText } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  signedIn = true
  navigate = mock(() => {})
  setRouterMock(() => '/cli', navigate)
  authorize = mock(() => Promise.resolve(Response.json({ code: 'WDJB-MJHT', expiresAt: '2026-12-22T10:10:00Z' }, { status: 201 })))
  globalThis.fetch = mock((url: string, init: RequestInit) => {
    if (url.endsWith('/v0/cli/authorize')) return authorize(url, init)
    if (!signedIn) return Promise.resolve(new Response(null, { status: 401 }))
    return Promise.resolve(Response.json(url.endsWith('/v0/orgs') ? [] : user))
  }) as never
})

afterEach(async () => {
  jest.useRealTimers()
  await act(() => root.unmount())
  globalThis.fetch = originalFetch
  if (originalAPI === undefined) delete process.env.VITE_API_URL; else process.env.VITE_API_URL = originalAPI
  if (originalAuth === undefined) delete process.env.VITE_AUTH_URL; else process.env.VITE_AUTH_URL = originalAuth
  await browser.happyDOM.close()
})

async function settle(action?: () => void) { await act(async () => { action?.(); await new Promise((resolve) => setTimeout(resolve, 10)) }) }
async function render(value = challenge) {
  await settle(() => root.render(<SessionGate><CLILogin challenge={value} /></SessionGate>))
  await settle()
}
function button(label: string) { return [...container.querySelectorAll('button')].find((element) => element.textContent === label)! }
function heading() { return container.querySelector('h1')?.textContent }

test('/cli reads the challenge from the URL', () => {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: ['/'] }) })
  const match = router.matchRoutes('/cli', { challenge }).at(-1)
  expect(match?.routeId).toBe('/cli')
  expect(match?.search).toEqual({ challenge })
  expect(router.matchRoutes('/cli', {}).at(-1)?.search).toEqual({ challenge: '' })
})

test('signed-out users keep the challenge through Google sign-in', async () => {
  signedIn = false
  await render()
  expect(heading()).toBe('Sign in to Keysy')
  expect(container.textContent).toContain('to continue to Keysy CLI')
  expect(navigate).not.toHaveBeenCalled()
  const link = container.querySelector<HTMLAnchorElement>('a.auth-button')!
  expect(link.getAttribute('href')).toBe('https://auth.keysy.net/v0/auth/google')
  link.addEventListener('click', (event) => event.preventDefault())
  await settle(() => link.click())
  expect(browser.sessionStorage.getItem(key)).toBe(challenge)

  const landing = () => {
    try { landingRoute.options.beforeLoad!({} as never) } catch (error) { return (error as { options: object }).options }
  }
  expect(landing()).toMatchObject({ to: '/cli', search: { challenge }, replace: true })
  expect(landing()).toMatchObject({ to: '/secrets', replace: true })
})

test('authorizing shows a code to copy, outside the app shell', async () => {
  await render()
  expect(heading()).toBe('Authorize Keysy CLI')
  expect(container.textContent).toContain('Signed in as sam@acme.dev')
  expect(container.querySelector('.dashboard')).toBeNull()
  expect(navigate).not.toHaveBeenCalled()
  expect(authorize).not.toHaveBeenCalled()

  await settle(() => button('Authorize').click())
  expect(authorize).toHaveBeenCalledTimes(1)
  const [url, init] = authorize.mock.calls[0] as [string, RequestInit]
  expect([url, init.method, init.body]).toEqual(['https://api.keysy.net/v0/cli/authorize', 'POST', JSON.stringify({ codeChallenge: challenge })])
  expect(heading()).toBe('Paste this code in your terminal')
  expect(container.querySelector('.cli-login-code')?.textContent).toBe('WDJB-MJHT')

  await settle(() => button('Copy code').click())
  expect(writeText).toHaveBeenCalledWith('WDJB-MJHT')
  expect(button('Copied')).toBeDefined()
})

test('a copy failure asks the user to copy by hand', async () => {
  writeText.mockImplementation(() => Promise.reject(new Error('Denied')))
  await render()
  await settle(() => button('Authorize').click())
  await settle(() => button('Copy code').click())
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not copy. Select the code and copy it.')
})

test('cancel does not authorize', async () => {
  await render()
  await settle(() => button('Cancel').click())
  expect(heading()).toBe('Sign-in cancelled')
  expect(authorize).not.toHaveBeenCalled()
})

for (const value of ['', 'short', `${challenge}=`, `${challenge.slice(1)}/`]) {
  test(`invalid challenge "${value}" cannot be authorized`, async () => {
    await render(value)
    expect(heading()).toBe('Invalid sign-in link')
    expect(container.querySelector('button')).toBeNull()
  })
}

test('a used challenge asks for a new login', async () => {
  authorize.mockImplementation(() => Promise.resolve(new Response(null, { status: 409 })))
  await render()
  await settle(() => button('Authorize').click())
  expect(heading()).toBe('Sign-in link already used')
})

for (const [name, response] of [
  ['server error', () => Promise.resolve(new Response(null, { status: 500 }))],
  ['network error', () => Promise.reject(new TypeError('Network error'))],
  ['malformed code', () => Promise.resolve(Response.json({}, { status: 201 }))],
] as const) {
  test(`${name} can be retried`, async () => {
    authorize.mockImplementationOnce(response)
    await render()
    await settle(() => button('Authorize').click())
    expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not authorize Keysy CLI. Try again.')
    await settle(() => button('Authorize').click())
    expect(container.querySelector('.cli-login-code')).not.toBeNull()
  })
}

test('an expired session shows sign-in for the same challenge', async () => {
  await render()
  signedIn = false
  authorize.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await settle(() => button('Authorize').click())
  expect(heading()).toBe('Sign in to Keysy')
  expect(container.textContent).toContain('to continue to Keysy CLI')
  expect(navigate).not.toHaveBeenCalled()
})

test('the code disappears after 10 minutes', async () => {
  await render()
  jest.useFakeTimers()
  await act(async () => {
    button('Authorize').click()
    for (let i = 0; i < 20; i++) await Promise.resolve()
  })
  expect(container.querySelector('.cli-login-code')).not.toBeNull()
  await act(async () => { jest.advanceTimersByTime(10 * 60 * 1000 - 1) })
  expect(container.querySelector('.cli-login-code')).not.toBeNull()
  await act(async () => { jest.advanceTimersByTime(1) })
  expect(heading()).toBe('Code expired')
  expect(container.textContent).not.toContain('WDJB-MJHT')
})
