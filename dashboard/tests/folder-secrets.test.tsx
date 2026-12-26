import { notifyManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { CurrentUserContext } = await import('../src/components/current-user')
const { default: FolderSecrets } = await import('../src/components/folder-secrets')

let browser: Window
let root: Root
let container: HTMLDivElement
let client: QueryClient
const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
const apiFolders = [
  { folder: 'production/api', keys: ['DATABASE_URL', 'EMPTY', 'PEM'] },
  { folder: 'staging', keys: ['DATABASE_URL'] },
]
const values: Record<string, string> = { DATABASE_URL: 'postgres://db', EMPTY: '', PEM: 'line 1\nline 2' }
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
let request: ReturnType<typeof mock>

beforeEach(() => {
  notifyManager.setScheduler(queueMicrotask)
  process.env.VITE_API_URL = 'https://api.keysy.net'
  request = mock((url: string) => {
    const { pathname, searchParams } = new URL(url)
    if (pathname === '/v0/orgs/org-1/secrets') return Promise.resolve(Response.json(apiFolders))
    if (pathname === '/v0/orgs/org-1/secrets/value') return Promise.resolve(Response.json({ value: values[searchParams.get('key')!] }))
    return Promise.reject(new Error(`Unexpected request ${url}`))
  })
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

const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

async function renderFolder(folder: string, onSignedOut = () => {}) {
  const currentUser = { user, organizations: [organization], organization, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><FolderSecrets folder={folder} /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(settle)
}

const button = (label: string) => container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)
const click = (label: string) => act(async () => { button(label)!.click(); await settle() })
const shown = () => [...container.querySelectorAll('code')].map((item) => item.textContent)
const valueRequests = () => request.mock.calls.map(([url]) => url as string).filter((url) => url.includes('/secrets/value'))

function respondToValue(respond: () => Promise<Response>) {
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string) => url.includes('/secrets/value') ? respond() : original(url))
}

test('a folder lists its keys and hides every value without reading one', async () => {
  await renderFolder('production/api')
  expect(container.querySelector('h1')?.textContent).toBe('api')
  expect(container.querySelector('header a')?.getAttribute('href')).toBe('/orgs/org-1/secrets/production')
  expect([...container.querySelectorAll('.secret-key')].map((cell) => cell.textContent)).toEqual(['DATABASE_URL', 'EMPTY', 'PEM'])
  expect(shown()).toEqual([])
  expect(valueRequests()).toEqual([])
})

test('a click shows one value, and showing another hides the first', async () => {
  await renderFolder('production/api')
  await click('Show DATABASE_URL')
  expect(shown()).toEqual(['postgres://db'])
  expect(valueRequests()).toEqual(['https://api.keysy.net/v0/orgs/org-1/secrets/value?folder=production%2Fapi&key=DATABASE_URL'])
  await click('Show PEM')
  expect(shown()).toEqual(['line 1\nline 2'])
  await click('Hide PEM')
  expect(shown()).toEqual([])
  await click('Show EMPTY')
  expect(shown()).toEqual(['Empty'])
})

test('a value is never cached and is dropped when the folder changes', async () => {
  await renderFolder('production/api')
  await click('Show DATABASE_URL')
  expect(JSON.stringify(client.getQueryCache().getAll().map(({ state }) => state.data))).not.toContain('postgres://db')
  expect(JSON.stringify({ ...browser.localStorage })).not.toContain('postgres://db')
  await renderFolder('staging')
  expect(shown()).toEqual([])
  await renderFolder('production/api')
  expect(shown()).toEqual([])
})

test('a value that arrives after it was hidden stays hidden', async () => {
  let respond!: (response: Response) => void
  respondToValue(() => new Promise((resolve) => { respond = resolve }))
  await renderFolder('production/api')
  await click('Show DATABASE_URL')
  expect(button('Show DATABASE_URL')!.getAttribute('aria-busy')).toBe('true')
  await click('Show DATABASE_URL')
  await act(async () => { respond(Response.json({ value: 'late' })); await settle() })
  expect(shown()).toEqual([])
})

test('a failed read shows an error, and the next click tries again', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 503 })))
  await renderFolder('production/api')
  await click('Show DATABASE_URL')
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not show the value. Try again.')
  respondToValue(() => Promise.resolve(Response.json({ value: 'back' })))
  await click('Show DATABASE_URL')
  expect(shown()).toEqual(['back'])
  expect(container.querySelector('[role="alert"]')).toBeNull()
})

test('a missing secret reloads the folder list', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 404 })))
  await renderFolder('production/api')
  await click('Show DATABASE_URL')
  expect(request.mock.calls.filter(([url]) => (url as string).endsWith('/secrets'))).toHaveLength(2)
})

test('an ended session signs out', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 401 })))
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string) => url.endsWith('/v0/auth/refresh') ? Promise.resolve(new Response(null, { status: 401 })) : original(url))
  const onSignedOut = mock(() => {})
  await renderFolder('production/api', onSignedOut)
  await click('Show DATABASE_URL')
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('copy writes the shown value to the clipboard and reports a failure', async () => {
  const writeText = mock<(text: string) => Promise<void>>(() => Promise.resolve())
  Object.defineProperty(browser.navigator, 'clipboard', { value: { writeText }, configurable: true })
  await renderFolder('production/api')
  expect(button('Copy PEM')).toBeNull()
  await click('Show PEM')
  writeText.mockImplementationOnce(() => Promise.reject(new Error('blocked')))
  await click('Copy PEM')
  await click('Copy failed. Try again.')
  expect(writeText).toHaveBeenLastCalledWith('line 1\nline 2')
  expect(container.querySelector('[role="status"]')?.textContent).toBe('PEM copied')
})

test('parent and missing folders explain why there is no table', async () => {
  await renderFolder('production')
  expect(container.querySelector('.folder-secrets-message')?.textContent).toBe('This folder has only subfolders. Open one to see its secrets.')
  await renderFolder('prod')
  expect(container.querySelector('.folder-secrets-message')?.textContent).toBe('This folder does not exist or has no secrets.')
  expect(container.querySelector('table')).toBeNull()
})
