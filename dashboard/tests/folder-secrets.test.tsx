import { notifyManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { setRouterMock } = await import('./setup')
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
  expect(button('Copy PEM')).not.toBeNull()
  await click('Show PEM')
  writeText.mockImplementationOnce(() => Promise.reject(new Error('blocked')))
  await click('Copy PEM')
  await click('Copy failed. Try again.')
  expect(writeText).toHaveBeenLastCalledWith('line 1\nline 2')
  expect(button('PEM copied')).toBeTruthy()
})

function input(label: string, value: string) {
  const field = container.querySelector<HTMLInputElement>(`[aria-label="${label}"]`)!
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value')!.set!.call(field, value)
  return act(() => { field.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
}

const textButton = (text: string) => [...container.querySelectorAll<HTMLButtonElement>('button')].find((item) => item.textContent === text)
const press = (text: string) => act(async () => { textButton(text)!.click(); await settle() })
const submit = () => act(async () => { container.querySelector('.secret-form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }) as never); await settle() })
const saves = () => request.mock.calls.filter(([, init]) => init?.method === 'PATCH').map(([, init]) => JSON.parse(init.body))

function choose(item: string, key: string) {
  const menu = document.getElementById(`secret-menu-${key}`)!
  menu.hidePopover = () => {}
  return act(async () => { [...menu.querySelectorAll('button')].find(({ textContent }) => textContent === item)!.click(); await settle() })
}

const edit = (key: string) => choose('Edit', key)

function respondToSave(respond: () => Promise<Response>) {
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => init?.method === 'PATCH' ? respond() : original(url))
}

test('creating a secret saves it once and shows it in the table', async () => {
  respondToSave(() => {
    apiFolders[0].keys.push('NEW_KEY')
    return Promise.resolve(new Response(null, { status: 204 }))
  })
  await renderFolder('production/api')
  await press('Create secret')
  expect(container.querySelector('.account-save-bar')).toBeNull()
  await input('Key of new secret', 'NEW_KEY')
  await input('Value of NEW_KEY', 'secret')
  expect(container.querySelector('.account-save-count')?.textContent).toBe('1 unsaved change')
  await submit()
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'NEW_KEY', value: 'secret' }] }])
  expect(container.querySelector('.secret-draft')).toBeNull()
  expect([...container.querySelectorAll('.secret-key')].map((cell) => cell.textContent)).toContain('NEW_KEY')
  expect(JSON.stringify(client.getMutationCache().getAll()) + JSON.stringify(client.getQueryCache().getAll().map(({ state }) => state.data))).not.toContain('"secret"')
  apiFolders[0].keys.pop()
})

test('editing reads the value, and saves only what changed', async () => {
  respondToSave(() => Promise.resolve(new Response(null, { status: 204 })))
  await renderFolder('production/api')
  await edit('DATABASE_URL')
  expect(container.querySelector<HTMLTextAreaElement>('textarea')!.value).toBe('postgres://db')
  await edit('PEM')
  await input('Key of DATABASE_URL', 'DB_URL')
  await input('Value of PEM', 'line 3')
  expect(container.querySelector('.account-save-count')?.textContent).toBe('2 unsaved changes')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'DATABASE_URL', newKey: 'DB_URL' }, { key: 'PEM', value: 'line 3' }] }])
})

test('editing keeps Windows line endings', async () => {
  respondToValue(() => Promise.resolve(Response.json({ value: 'a\r\nb' })))
  const withValue = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => init?.method === 'PATCH' ? Promise.resolve(new Response(null, { status: 204 })) : withValue(url))
  await renderFolder('production/api')
  await edit('PEM')
  await input('Value of PEM', 'a\nc')
  await submit()
  expect(saves()[0].changes).toEqual([{ key: 'PEM', value: 'a\r\nc' }])
})

test('an invalid key explains the problem and cannot be saved', async () => {
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'PEM')
  expect(container.querySelector('.secret-draft .secret-error')?.textContent).toBe('This key already exists.')
  expect(textButton('Save')!.disabled).toBe(true)
  await submit()
  expect(saves()).toEqual([])
})

test('a rejected or failed save keeps the draft', async () => {
  const draft = () => container.querySelector<HTMLInputElement>('.secret-draft input')?.value
  respondToSave(() => Promise.resolve(Response.json({ error: { code: 'PARENT_HAS_SECRETS' } }, { status: 409 })))
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  await submit()
  expect(container.querySelector('p.secret-error[role="alert"]')?.textContent).toBe('A parent folder holds secrets, so it cannot have subfolders.')
  expect(draft()).toBe('NEW_KEY')
  respondToSave(() => Promise.reject(new Error('offline')))
  await submit()
  expect(container.querySelector('.account-save-error')?.textContent).toBe("Couldn't reach Keysy")
  respondToSave(() => Promise.resolve(new Response(null, { status: 503, headers: { 'X-Request-ID': 'request-1' } })))
  await submit()
  expect(container.querySelector('.save-failed-request-id code')?.textContent).toBe('request-1')
  expect(draft()).toBe('NEW_KEY')
  await press('Discard')
  expect(draft()).toBeUndefined()
})

test('a new folder starts with a blank row, and a parent folder asks for a folder', async () => {
  await renderFolder('production/new')
  expect(container.querySelector('.secret-draft input')?.getAttribute('placeholder')).toBe('KEY_NAME')
  await renderFolder('production')
  expect([...container.querySelectorAll('tbody a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([['api/', '/orgs/org-1/secrets/production/api']])
  const visited: string[] = []
  setRouterMock(() => '/', ({ to }) => { visited.push(to) })
  await press('Create secret')
  await renderFolder('production')
  const field = container.querySelector<HTMLInputElement>('dialog input')!
  expect(field.value).toBe('production/')
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value')!.set!.call(field, 'production/worker')
  await act(() => { field.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
  await act(() => { container.querySelector('dialog form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }) as never) })
  expect(visited).toEqual(['/orgs/org-1/secrets/production/worker'])
})

const deleteDialog = () => [...container.querySelectorAll('dialog')].find((item) => item.querySelector('h2')?.textContent?.startsWith('Delete '))!
const confirmDelete = () => act(async () => { [...deleteDialog().querySelectorAll('button')].at(-1)!.click(); await settle() })
const keys = () => [...container.querySelectorAll('.secret-key')].map((cell) => cell.textContent)

function serveFolders() {
  let folders = structuredClone(apiFolders)
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') {
      const { folder, changes } = JSON.parse(init.body as string) as { folder: string; changes: { key: string }[] }
      folders = folders.map((item) => item.folder === folder ? { folder, keys: item.keys.filter((key) => !changes.some((change) => change.key === key)) } : item).filter((item) => item.keys.length)
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    return url.endsWith('/secrets') ? Promise.resolve(Response.json(folders)) : original(url)
  })
}

test('deleting asks first, removes one secret, and keeps the other drafts', async () => {
  serveFolders()
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  await click('Show PEM')
  await choose('Delete', 'PEM')
  expect(deleteDialog().open).toBe(true)
  expect(deleteDialog().querySelector('h2')?.textContent).toBe('Delete PEM?')
  expect(shown()).toEqual([])
  await act(async () => { deleteDialog().querySelector('button')!.click(); await settle() })
  expect(deleteDialog().open).toBe(false)
  expect(saves()).toEqual([])
  await choose('Delete', 'PEM')
  await confirmDelete()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', delete: true }] }])
  expect(deleteDialog().open).toBe(false)
  expect(keys()).toEqual(['DATABASE_URL', 'EMPTY'])
  expect(container.querySelector<HTMLInputElement>('.secret-draft input')?.value).toBe('NEW_KEY')
})

test('deleting the last secret leaves an empty folder page', async () => {
  serveFolders()
  await renderFolder('staging')
  await choose('Delete', 'DATABASE_URL')
  await confirmDelete()
  expect(container.querySelector('.account-table-empty')?.textContent).toBe('No secrets in this folder')
})

test('a failed delete keeps the secret and can be tried again', async () => {
  respondToSave(() => Promise.reject(new Error('offline')))
  await renderFolder('production/api')
  await choose('Delete', 'PEM')
  await confirmDelete()
  expect(deleteDialog().open).toBe(true)
  expect(deleteDialog().querySelector('[role="alert"]')?.textContent).toBe('Could not delete PEM. Try again.')
  expect(keys()).toContain('PEM')
  respondToSave(() => Promise.resolve(Response.json({ error: { code: 'SECRETS_FORBIDDEN' } }, { status: 403 })))
  await confirmDelete()
  expect(deleteDialog().querySelector('[role="alert"]')?.textContent).toBe('Only the Owner and Admins can change secrets.')
  serveFolders()
  await confirmDelete()
  expect(deleteDialog().open).toBe(false)
  expect(keys()).not.toContain('PEM')
})

test('root lists direct folders in name order', async () => {
  await renderFolder('')
  expect(container.querySelector('h1')?.textContent).toBe('Secrets')
  expect(container.querySelector('header .account-page-slash')).toBeNull()
  expect([...container.querySelectorAll('tbody a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([['production/', '/orgs/org-1/secrets/production'], ['staging/', '/orgs/org-1/secrets/staging']])
})

test('secret keys have provider and fallback icons', async () => {
  await renderFolder('production/api')
  const cells = [...container.querySelectorAll('.secret-key')]
  expect(cells[0].querySelector('svg')?.getAttribute('fill')).toBe('#4169E1')
  expect(cells[1].querySelector('svg.lucide-key-round')).not.toBeNull()
})

test('copy reads a hidden value without showing it or hiding another value', async () => {
  let copied = ''
  let called = false
  const originalItem = globalThis.ClipboardItem
  class Item { constructor(public values: Record<string, Promise<Blob>>) {} }
  Object.assign(globalThis, { ClipboardItem: Item })
  Object.defineProperty(browser.navigator, 'clipboard', { configurable: true, value: { write: (items: Item[]) => { called = true; return items[0].values['text/plain'].then(async (blob) => { copied = await blob.text() }) } } })
  try {
    await renderFolder('production/api')
    await click('Show PEM')
    await act(() => { button('Copy DATABASE_URL')!.click(); expect(called).toBe(true) })
    await act(settle)
    expect(copied).toBe('postgres://db')
    expect(shown()).toEqual(['line 1\nline 2'])
    expect(container.textContent).not.toContain('postgres://db')
    expect(JSON.stringify(client.getQueryCache().getAll().map(({ state }) => state.data))).not.toContain('postgres://db')
  } finally { Object.assign(globalThis, { ClipboardItem: originalItem }) }
})

test('copy failure shows an error and unavailable reloads the folders', async () => {
  const originalItem = globalThis.ClipboardItem
  class Item { constructor(public values: Record<string, Promise<Blob>>) {} }
  Object.assign(globalThis, { ClipboardItem: Item })
  Object.defineProperty(browser.navigator, 'clipboard', { configurable: true, value: { write: (items: Item[]) => items[0].values['text/plain'].then(() => {}) } })
  try {
    respondToValue(() => Promise.resolve(new Response(null, { status: 404 })))
    await renderFolder('production/api')
    await click('Copy PEM')
    expect(button('Copy failed. Try again.')).toBeTruthy()
    expect(container.querySelector('.secret-value-error')?.textContent).toBe('Could not copy the value. Try again.')
    expect(request.mock.calls.filter(([url]) => (url as string).endsWith('/secrets'))).toHaveLength(2)
  } finally { Object.assign(globalThis, { ClipboardItem: originalItem }) }
})

test('a signed-out copy calls onSignedOut', async () => {
  const originalItem = globalThis.ClipboardItem
  class Item { constructor(public values: Record<string, Promise<Blob>>) {} }
  Object.assign(globalThis, { ClipboardItem: Item })
  Object.defineProperty(browser.navigator, 'clipboard', { configurable: true, value: { write: (items: Item[]) => items[0].values['text/plain'].then(() => {}) } })
  try {
    respondToValue(() => Promise.resolve(new Response(null, { status: 401 })))
    const original = request.getMockImplementation()!
    request.mockImplementation((url: string) => url.endsWith('/v0/auth/refresh') ? Promise.resolve(new Response(null, { status: 401 })) : original(url))
    const onSignedOut = mock(() => {})
    await renderFolder('production/api', onSignedOut)
    await click('Copy PEM')
    expect(onSignedOut).toHaveBeenCalledTimes(1)
  } finally { Object.assign(globalThis, { ClipboardItem: originalItem }) }
})

test('a pending copy ignores repeat clicks, does not abort a show read, and aborts on unmount', async () => {
  const originalItem = globalThis.ClipboardItem
  class Item { constructor(public values: Record<string, Promise<Blob>>) {} }
  Object.assign(globalThis, { ClipboardItem: Item })
  const write = mock((items: Item[]) => items[0].values['text/plain'].then(() => {}))
  Object.defineProperty(browser.navigator, 'clipboard', { configurable: true, value: { write } })
  const signals: AbortSignal[] = []
  const respond: ((response: Response) => void)[] = []
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => url.includes('/secrets/value')
    ? new Promise<Response>((resolve) => { signals.push(init!.signal as AbortSignal); respond.push(resolve) })
    : original(url, init))
  try {
    await renderFolder('production/api')
    await click('Show PEM')
    await click('Copy DATABASE_URL')
    await click('Copy DATABASE_URL')
    expect(write).toHaveBeenCalledTimes(1)
    expect(signals[0].aborted).toBe(false)
    await act(async () => { respond[0](Response.json({ value: 'visible' })); await settle() })
    expect(shown()).toEqual(['visible'])
    await act(() => root.render(null))
    expect(signals[1].aborted).toBe(true)
    await act(async () => { respond[1](Response.json({ value: 'late' })); await settle() })
  } finally { Object.assign(globalThis, { ClipboardItem: originalItem }) }
})
