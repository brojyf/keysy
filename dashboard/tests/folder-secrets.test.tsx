import { notifyManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { setRouterMock } = await import('./setup')
const { CurrentUserContext } = await import('../src/components/current-user')
const { parseSecretFolders } = await import('../src/lib/secret-queries')
const { default: FolderSecrets } = await import('../src/components/folder-secrets')

let browser: Window
let root: Root
let container: HTMLDivElement
let client: QueryClient
const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
const apiFolders = [
  { folder: 'production/api', keys: ['DATABASE_URL', 'EMPTY', 'PEM'], updatedAt: '2025-01-01T00:00:00Z' },
  { folder: 'staging', keys: ['DATABASE_URL'], updatedAt: '2025-01-01T00:00:00Z' },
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

async function renderFolder(folder: string, onSignedOut = () => {}, selectedOrganization = organization) {
  const currentUser = { user, organizations: [selectedOrganization], organization: selectedOrganization, onSignedOut } as never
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

test('opening a second unchanged value closes the first', async () => {
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of DATABASE_URL"]')?.value).toBe('postgres://db')
  await click('Edit PEM')
  expect(container.querySelector('[aria-label="Value of DATABASE_URL"]')).toBeNull()
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')?.value).toBe('line 1\nline 2')
})

test('a value is never cached and is dropped when the folder changes', async () => {
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  expect(JSON.stringify(client.getQueryCache().getAll().map(({ state }) => state.data))).not.toContain('postgres://db')
  expect(JSON.stringify({ ...browser.localStorage })).not.toContain('postgres://db')
  await renderFolder('staging')
  expect(shown()).toEqual([])
  await renderFolder('production/api')
  expect(shown()).toEqual([])
})

test('opening another row aborts the previous read', async () => {
  const signals: AbortSignal[] = []
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => url.includes('/secrets/value') ? new Promise<Response>(() => { signals.push(init!.signal as AbortSignal) }) : original(url, init))
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  await click('Edit PEM')
  expect(signals[0].aborted).toBe(true)
})

test('a failed read shows an error, and the next click tries again', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 503 })))
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not show the value. Try again.')
  respondToValue(() => Promise.resolve(Response.json({ value: 'back' })))
  await click('Edit DATABASE_URL')
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of DATABASE_URL"]')?.value).toBe('back')
  expect(container.querySelector('[role="alert"]')).toBeNull()
})

test('a missing secret reloads the folder list', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 404 })))
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  expect(request.mock.calls.filter(([url]) => (url as string).endsWith('/secrets'))).toHaveLength(2)
})

test('an ended session signs out', async () => {
  respondToValue(() => Promise.resolve(new Response(null, { status: 401 })))
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string) => url.endsWith('/v0/auth/refresh') ? Promise.resolve(new Response(null, { status: 401 })) : original(url))
  const onSignedOut = mock(() => {})
  await renderFolder('production/api', onSignedOut)
  await click('Edit DATABASE_URL')
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('copy writes the shown value to the clipboard and reports a failure', async () => {
  const writeText = mock<(text: string) => Promise<void>>(() => Promise.resolve())
  Object.defineProperty(browser.navigator, 'clipboard', { value: { writeText }, configurable: true })
  await renderFolder('production/api')
  expect(button('Copy PEM')).not.toBeNull()
  await click('Edit PEM')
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

const edit = (key: string) => click(`Edit ${key}`)

function remove(key: string) {
  const menu = container.querySelector<HTMLDivElement>(`#secret-menu-${key}`)!
  menu.hidePopover = () => {}
  return act(async () => { [...menu.querySelectorAll('button')].find((item) => item.textContent === 'Delete')!.click(); await settle() })
}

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
  await input('Key of DATABASE_URL', 'DB_URL')
  await edit('PEM')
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
  expect(container.querySelector('.request-id code')?.textContent).toBe('request-1')
  expect(draft()).toBe('NEW_KEY')
  await press('Discard')
  expect(draft()).toBeUndefined()
})

test('a parent folder creates a path draft', async () => {
  await renderFolder('production')
  await press('Create secret')
  expect(container.querySelector('.secret-draft input')?.getAttribute('placeholder')).toBe('folder/KEY_NAME')
  await input('Key of new secret', 'worker/KEY')
  expect(container.querySelector('.secret-hint')?.textContent).toBe('Creates folder production/worker')
})

test('a folder with one subfolder still lists it', async () => {
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string) => url.endsWith('/secrets')
    ? Promise.resolve(Response.json(['api', 'auth'].map((name) => ({ folder: `infra/us-east/k8s/${name}`, keys: ['KEY'], updatedAt: '2025-01-01T00:00:00Z' }))))
    : original(url))
  await renderFolder('infra/us-east')
  expect([...container.querySelectorAll('tbody a')].map((link) => link.getAttribute('href'))).toEqual(['/orgs/org-1/secrets/infra/us-east/k8s'])
  await renderFolder('infra/us-east/k8s')
  expect([...container.querySelectorAll('tbody a')].map((link) => link.getAttribute('href'))).toEqual(['/orgs/org-1/secrets/infra/us-east/k8s/api', '/orgs/org-1/secrets/infra/us-east/k8s/auth'])
})

function serveFolders() {
  let folders = structuredClone(apiFolders)
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') {
      const { folder, changes } = JSON.parse(init.body as string) as { folder: string; changes: { key: string }[] }
      folders = folders.map((item) => item.folder === folder ? { ...item, folder, keys: item.keys.filter((key) => !changes.some((change) => change.key === key)) } : item).filter((item) => item.keys.length)
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    return url.endsWith('/secrets') ? Promise.resolve(Response.json(folders)) : original(url)
  })
}

test('delete and undo stage changes, and save combines them with drafts', async () => {
  serveFolders()
  await renderFolder('production/api')
  await remove('PEM')
  expect(button('Undo delete PEM')).not.toBeNull()
  expect(container.querySelector('.account-save-count')?.textContent).toBe('1 unsaved change')
  await click('Undo delete PEM')
  expect(button('More actions for PEM')).not.toBeNull()
  await remove('PEM')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'NEW_KEY', value: '' }, { key: 'PEM', delete: true }] }])
})

test('undo restores an edited key, value, and note without reading again', async () => {
  noted()
  await renderFolder('production/api')
  await edit('DATABASE_URL')
  await input('Key of DATABASE_URL', 'DB_URL')
  await input('Value of DATABASE_URL', 'new value')
  await click('Edit note of DATABASE_URL')
  await input('Note of DATABASE_URL', 'New note')
  await remove('DATABASE_URL')
  expect(container.querySelector('[aria-label="Value of DATABASE_URL"]')).toBeNull()
  expect(button('Rename DATABASE_URL')?.textContent).toBe('DATABASE_URL')
  expect(button('Rename DATABASE_URL')?.disabled).toBe(true)
  expect(button('Edit DATABASE_URL')?.textContent).toBe('••••••••••••')
  expect(button('Edit DATABASE_URL')?.disabled).toBe(true)
  expect(button('Edit note of DATABASE_URL')?.textContent).toBe('Primary')
  expect(button('Edit note of DATABASE_URL')?.disabled).toBe(true)
  expect(container.querySelector('.account-save-count')?.textContent).toBe('1 unsaved change')

  await click('Undo delete DATABASE_URL')
  expect(container.querySelector<HTMLInputElement>('[aria-label="Key of DATABASE_URL"]')?.value).toBe('DB_URL')
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of DATABASE_URL"]')?.value).toBe('new value')
  expect(button('Edit note of DATABASE_URL')?.textContent).toBe('New note')
  expect(valueRequests()).toHaveLength(1)
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'DATABASE_URL', newKey: 'DB_URL', value: 'new value', note: 'New note' }] }])
})

test('undo restores an invalid unread rename and saving it while marked sends only the delete', async () => {
  serveFolders()
  await renderFolder('production/api')
  await click('Rename PEM')
  await input('Key of PEM', 'EMPTY')
  expect(textButton('Save')?.disabled).toBe(true)
  await remove('PEM')
  expect(container.querySelector('.account-save-count')?.textContent).toBe('1 unsaved change')
  expect(textButton('Save')?.disabled).toBe(false)

  await click('Undo delete PEM')
  expect(button('Rename PEM')?.textContent).toBe('EMPTY')
  expect(textButton('Save')?.disabled).toBe(true)
  await remove('PEM')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', delete: true }] }])
  expect(valueRequests()).toEqual([])
})

test('a marked rename frees its draft name and undo keeps the unchanged value masked', async () => {
  await renderFolder('production/api')
  await edit('PEM')
  await input('Key of PEM', 'NEW_KEY')
  await remove('PEM')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  expect(textButton('Save')?.disabled).toBe(false)

  await click('Undo delete PEM')
  expect(button('Rename PEM')?.textContent).toBe('NEW_KEY')
  expect(button('Edit PEM')?.textContent).toBe('••••••••••••')
  expect(textButton('Save')?.disabled).toBe(true)
  expect(valueRequests()).toHaveLength(1)
})

test('discard and failed saves retain the correct delete state', async () => {
  respondToSave(() => Promise.reject(new Error('offline')))
  await renderFolder('production/api')
  await remove('PEM')
  await submit()
  expect(button('Undo delete PEM')).not.toBeNull()
  await press('Discard')
  expect(button('More actions for PEM')).not.toBeNull()
})

test('discard aborts a pending edit read and ignores a late value', async () => {
  const response = Promise.withResolvers<Response>()
  respondToValue(() => response.promise)
  await renderFolder('production/api')
  await remove('PEM')
  await edit('DATABASE_URL')
  expect(button('Edit DATABASE_URL')?.getAttribute('aria-busy')).toBe('true')
  const signal = request.mock.calls.find(([url]) => url.includes('/secrets/value'))![1].signal as AbortSignal

  await press('Discard')
  const busyAfterDiscard = button('Edit DATABASE_URL')?.getAttribute('aria-busy')
  const abortedAfterDiscard = signal.aborted
  const focused = button('Edit EMPTY')!
  await act(() => focused.focus())
  expect(document.activeElement).toBe(focused)
  await act(async () => { response.resolve(Response.json({ value: 'late value' })); await settle() })

  expect({ busyAfterDiscard, abortedAfterDiscard, editor: container.querySelector('[aria-label="Value of DATABASE_URL"]')?.tagName, keptFocus: document.activeElement === focused }).toEqual({
    busyAfterDiscard: null, abortedAfterDiscard: true, editor: undefined, keptFocus: true,
  })
})

test('root lists direct folders in name order', async () => {
  await renderFolder('')
  expect(container.querySelector('h1')?.textContent).toBe('Secrets')
  expect(container.querySelector('header .account-page-slash')).toBeNull()
  expect([...container.querySelectorAll('tbody a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([['production', '/orgs/org-1/secrets/production'], ['staging', '/orgs/org-1/secrets/staging']])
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
    await click('Edit PEM')
    await act(() => { button('Copy DATABASE_URL')!.click(); expect(called).toBe(true) })
    await act(settle)
    expect(copied).toBe('postgres://db')
    expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')?.value).toBe('line 1\nline 2')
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
    await click('Edit PEM')
    await click('Copy DATABASE_URL')
    await click('Copy DATABASE_URL')
    expect(write).toHaveBeenCalledTimes(1)
    expect(signals[0].aborted).toBe(false)
    await act(async () => { respond[0](Response.json({ value: 'visible' })); await settle() })
    expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')?.value).toBe('visible')
    await act(() => root.render(null))
    expect(signals[1].aborted).toBe(true)
    await act(async () => { respond[1](Response.json({ value: 'late' })); await settle() })
  } finally { Object.assign(globalThis, { ClipboardItem: originalItem }) }
})

test('clicking a masked value opens it for editing', async () => {
  await renderFolder('production/api')
  await click('Edit DATABASE_URL')
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of DATABASE_URL"]')?.value).toBe('postgres://db')
})

test('an unchanged edit closes on leaving the row and Escape closes an edit', async () => {
  await renderFolder('production/api')
  await click('Edit PEM')
  const field = container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')!
  await act(async () => { button('Edit EMPTY')!.focus(); await settle() })
  expect(container.contains(field)).toBe(false)
  await click('Edit PEM')
  const edited = container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')!
  await act(() => { edited.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }) as never) })
  expect(container.contains(edited)).toBe(false)
})

test('a path draft reports errors and counts nested folders', async () => {
  await renderFolder('')
  expect([...container.querySelectorAll('.folder-secrets-table tbody tr')].map((row) => [...row.querySelectorAll('td')].slice(0, 2).map((cell) => cell.textContent))).toEqual([['production', '3'], ['staging', '1']])
  await press('Create secret')
  await input('Key of new secret', 'KEY')
  expect(container.querySelector('.secret-error')?.textContent).toBe('Enter a folder and a key, such as production/API_KEY.')
  await input('Key of KEY', 'production/api/DATABASE_URL')
  expect(container.querySelector('.secret-error')?.textContent).toBe('This key already exists.')
  await input('Key of production/api/DATABASE_URL', 'Bad/KEY')
  expect(container.querySelector('.secret-error')?.textContent).toContain('Use a-z')
})


test('saving a path sends one folder patch and navigates', async () => {
  const visited: string[] = []
  setRouterMock(() => '/', ({ to }) => { visited.push(to) })
  respondToSave(() => Promise.resolve(new Response(null, { status: 204 })))
  await renderFolder('')
  await press('Create secret')
  await input('Key of new secret', 'web/cdn/API_KEY')
  await input('Value of web/cdn/API_KEY', 'secret')
  await submit()
  expect(saves()).toEqual([{ folder: 'web/cdn', changes: [{ key: 'API_KEY', value: 'secret' }] }])
  expect(visited).toEqual(['/orgs/org-1/secrets/web/cdn'])
})

test('window blur keeps an unchanged open row while focus stays inside it', async () => {
  await renderFolder('production/api')
  await click('Edit PEM')
  const field = container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')!
  await act(async () => { field.focus(); window.dispatchEvent(new browser.Event('blur') as never); await settle() })
  expect(container.contains(field)).toBe(true)
})

test('a deleted key remains unavailable to a new draft', async () => {
  await renderFolder('production/api')
  await remove('PEM')
  await press('Create secret')
  await input('Key of new secret', 'PEM')
  expect(container.querySelector('.secret-draft .secret-error')?.textContent).toBe('This key already exists.')
})

test('a key in a secret folder cannot contain a slash', async () => {
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'web/KEY')
  expect(container.querySelector('.secret-draft .secret-error')?.textContent).toContain('Use up to 64 characters')
})


test('folder rows show the newest descendant update', async () => {
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => url.endsWith('/secrets')
    ? Promise.resolve(Response.json([{ folder: 'production/api', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' }, { folder: 'production/web', keys: ['B', 'C'], updatedAt: '2025-02-01T00:00:00Z' }]))
    : original(url, init))
  await renderFolder('')
  expect([...container.querySelectorAll('th')].map((th) => th.textContent)).toEqual(['Folder', 'Secrets', 'Last updated'])
  const time = container.querySelector('tbody time')!
  expect(time.getAttribute('datetime')).toBe('2025-02-01T00:00:00Z')
  expect(time.title).toBe(new Date('2025-02-01T00:00:00Z').toLocaleString())
})

test('folder headers sort by name and update time', async () => {
  const folders = [
    { folder: 'zeta/old', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' },
    { folder: 'zeta/new', keys: ['B'], updatedAt: '2025-03-01T00:00:00Z' },
    { folder: 'beta', keys: ['C'], updatedAt: '2025-03-01T01:00:00+01:00' },
    { folder: 'alpha', keys: ['D'], updatedAt: '2025-02-01T00:00:00Z' },
  ]
  request.mockImplementation((url: string) => url.endsWith('/secrets') ? Promise.resolve(Response.json(folders)) : Promise.reject(new Error(`Unexpected request ${url}`)))
  await renderFolder('')
  const names = () => [...container.querySelectorAll('.folder-secrets-table tbody tr')].map((row) => row.querySelector('td')!.textContent)
  const sort = () => [...container.querySelectorAll('.folder-secrets-table th')].map((th) => th.getAttribute('aria-sort'))
  expect(names()).toEqual(['alpha', 'beta', 'zeta'])
  expect(sort()).toEqual(['ascending', null, null])
  expect(container.querySelectorAll('.folder-secrets-table th button')).toHaveLength(2)
  expect(container.querySelector('.folder-secrets-table th:nth-child(2) button')).toBeNull()
  await press('Last updated')
  expect(names()).toEqual(['beta', 'zeta', 'alpha'])
  expect(sort()).toEqual([null, null, 'descending'])
  await press('Last updated')
  expect(names()).toEqual(['alpha', 'beta', 'zeta'])
  expect(sort()).toEqual([null, null, 'ascending'])
  await press('Folder')
  expect(names()).toEqual(['alpha', 'beta', 'zeta'])
  expect(sort()).toEqual(['ascending', null, null])
  await press('Folder')
  expect(names()).toEqual(['zeta', 'beta', 'alpha'])
})

test('folder sorting resets on navigation and survives a refetch', async () => {
  const folders = [
    { folder: 'alpha/a', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' },
    { folder: 'alpha/b', keys: ['B'], updatedAt: '2025-02-01T00:00:00Z' },
    { folder: 'beta/a', keys: ['C'], updatedAt: '2025-03-01T00:00:00Z' },
  ]
  request.mockImplementation((url: string) => url.endsWith('/secrets') ? Promise.resolve(Response.json(folders)) : Promise.reject(new Error(`Unexpected request ${url}`)))
  await renderFolder('')
  await press('Last updated')
  await act(async () => { await client.invalidateQueries({ queryKey: ['secret-folders'] }); await settle() })
  expect(container.querySelector('.folder-secrets-table th:nth-child(3)')?.getAttribute('aria-sort')).toBe('descending')
  expect(container.querySelector('.folder-secrets-table tbody tr td')?.textContent).toBe('beta')
  await renderFolder('alpha')
  expect(container.querySelector('.folder-secrets-table th:first-child')?.getAttribute('aria-sort')).toBe('ascending')
  expect(container.querySelector('.folder-secrets-table tbody tr td')?.textContent).toBe('a')
  await renderFolder('')
  expect(container.querySelector('.folder-secrets-table th:first-child')?.getAttribute('aria-sort')).toBe('ascending')
  await press('Last updated')
  await renderFolder('', () => {}, { ...organization, id: 'org-2' })
  expect(container.querySelector('.folder-secrets-table th:first-child')?.getAttribute('aria-sort')).toBe('ascending')
  expect(container.querySelector('.folder-secrets-table tbody tr td')?.textContent).toBe('alpha')
})


test('folder timestamps are required and parseable', () => {
  for (const updatedAt of [undefined, null, 123, 'invalid']) {
    expect(() => parseSecretFolders([{ folder: 'api', keys: ['A'], updatedAt }])).toThrow()
  }
  expect(parseSecretFolders([{ folder: 'api', keys: ['A'], updatedAt: '2025-01-01T00:00:00Z' }])[0].updatedAt).toBe('2025-01-01T00:00:00Z')
})

const noted = () => {
  const original = request.getMockImplementation()!
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') return Promise.resolve(new Response(null, { status: 204 }))
    if (new URL(url).pathname === '/v0/orgs/org-1/secrets') return Promise.resolve(Response.json([{ ...apiFolders[0], details: { DATABASE_URL: { note: 'Primary', expiresOn: '2000-01-01' } } }, apiFolders[1]]))
    return original(url)
  })
}

test('a row shows its note and expiry', async () => {
  noted()
  await renderFolder('production/api')
  expect(button('Edit note of DATABASE_URL')!.textContent).toBe('Primary')
  expect(button('Edit note of PEM')!.textContent).toBe('—')
  expect(container.querySelector('.secret-expiry-urgent')!.textContent).toBe('Expired')
})

test('read, edit, and deleted cells share one field box', async () => {
  noted()
  await renderFolder('production/api')
  const row = () => [...container.querySelectorAll('tbody tr')].find((item) => item.querySelector('[aria-label$="PEM"]'))!
  const cells = () => [...row().querySelectorAll('td')]
  const layout = () => cells().slice(0, 4).map((cell) => cell.querySelectorAll('.secret-field').length)
  const valueCell = () => [...cells()[1].querySelector('.secret-value')!.children].slice(0, 2).map((item) => item.classList.contains('secret-field') ? 'field' : item.getAttribute('aria-label'))
  const expectSameLayout = (copy: string[] = ['Copy PEM']) => {
    expect(layout()).toEqual([1, 1, 1, 1])
    expect(valueCell()).toEqual(['field', ...copy])
  }
  expectSameLayout()
  await click('Rename PEM')
  expectSameLayout()
  await click('Edit note of PEM')
  expectSameLayout()
  await click('Edit PEM')
  expect(container.querySelector('[aria-label="Value of PEM"]')).not.toBeNull()
  expectSameLayout()
  await remove('PEM')
  expectSameLayout([])
})

test('saving a note sends only the note and reads no value', async () => {
  noted()
  await renderFolder('production/api')
  await click('Edit note of PEM')
  await input('Note of PEM', 'Signing key')
  expect(container.textContent).toContain('1 unsaved change')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', note: 'Signing key' }] }])
  expect(valueRequests()).toEqual([])
})

test('a note and a rename of one key are one change, and Escape restores the note', async () => {
  noted()
  await renderFolder('production/api')
  await click('Edit note of DATABASE_URL')
  await input('Note of DATABASE_URL', '')
  await edit('DATABASE_URL')
  await input('Key of DATABASE_URL', 'DB_URL')
  expect(container.textContent).toContain('1 unsaved change')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'DATABASE_URL', newKey: 'DB_URL', note: '' }] }])
})

test('a new secret can have a note', async () => {
  noted()
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'TOKEN')
  await input('Note of TOKEN', 'CI only')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'TOKEN', value: '', note: 'CI only' }] }])
})

const keyInput = () => container.querySelector<HTMLInputElement>('input[aria-label^="Key of"]')

test('the key column is headed Secret', async () => {
  noted()
  await renderFolder('production/api')
  expect(container.querySelector('thead th')!.textContent).toBe('Secret')
})

test('renaming by clicking a key reads no value', async () => {
  noted()
  await renderFolder('production/api')
  await click('Rename PEM')
  await input('Key of PEM', 'PEM_KEY')
  expect(container.textContent).toContain('1 unsaved change')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', newKey: 'PEM_KEY' }] }])
  expect(valueRequests()).toEqual([])
})

test('a rename stays discarded when a missing key returns after a refetch', async () => {
  let keys = apiFolders[0].keys
  request.mockImplementation(() => Promise.resolve(Response.json([{ ...apiFolders[0], keys }])))
  respondToSave(() => {
    keys = keys.filter((key) => key !== 'PEM')
    return Promise.resolve(Response.json({ error: { code: 'SECRET_NOT_FOUND' } }, { status: 409 }))
  })
  await renderFolder('production/api')
  await click('Rename PEM')
  await input('Key of PEM', 'PEM_KEY')
  await submit()
  expect(container.querySelector('p.secret-error[role="alert"]')?.textContent).toBe('A key that you renamed no longer exists.')
  expect(button('Edit PEM')).toBeNull()

  keys = apiFolders[0].keys
  await act(async () => { await client.invalidateQueries({ queryKey: ['secret-folders'] }); await settle() })
  expect(button('Edit PEM')).not.toBeNull()
  await click('Rename EMPTY')
  await input('Key of EMPTY', 'OTHER')
  respondToSave(() => Promise.resolve(new Response(null, { status: 204 })))
  await submit()
  expect(saves()).toEqual([
    { folder: 'production/api', changes: [{ key: 'PEM', newKey: 'PEM_KEY' }] },
    { folder: 'production/api', changes: [{ key: 'EMPTY', newKey: 'OTHER' }] },
  ])
})

test('a refetch clears the missing key and its pending read but keeps unrelated drafts', async () => {
  let keys = apiFolders[0].keys
  let failRefresh = false
  request.mockImplementation(() => Promise.resolve(failRefresh
    ? new Response(null, { status: 503 })
    : Response.json([{ ...apiFolders[0], keys }])))
  const response = Promise.withResolvers<Response>()
  respondToValue(() => response.promise)
  respondToSave(() => Promise.resolve(new Response(null, { status: 204 })))
  const refresh = () => act(async () => { await client.invalidateQueries({ queryKey: ['secret-folders'] }); await settle() })

  await renderFolder('production/api')
  await click('Rename EMPTY')
  await input('Key of EMPTY', 'OTHER')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  await click('Edit note of PEM')
  await input('Note of PEM', 'Old note')
  await edit('PEM')

  failRefresh = true
  await refresh()
  expect(button('Edit PEM')?.getAttribute('aria-busy')).toBe('true')
  expect(container.querySelector('.account-save-count')?.textContent).toBe('3 unsaved changes')

  failRefresh = false
  keys = keys.filter((key) => key !== 'PEM')
  await refresh()
  expect(button('Edit PEM')).toBeNull()
  keys = apiFolders[0].keys
  await refresh()
  await act(async () => { response.resolve(Response.json({ value: 'late value' })); await settle() })

  expect(button('Edit PEM')?.getAttribute('aria-busy')).toBeNull()
  expect(container.querySelector('[aria-label="Value of PEM"]')).toBeNull()
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'NEW_KEY', value: '' }, { key: 'EMPTY', newKey: 'OTHER' }] }])
})

test('a duplicate renamed key cannot be saved, and Escape restores the key', async () => {
  noted()
  await renderFolder('production/api')
  await click('Rename PEM')
  await input('Key of PEM', 'EMPTY')
  expect(container.textContent).toContain('This key already exists.')
  await submit()
  expect(saves()).toEqual([])
  await act(() => { keyInput()!.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }) as never) })
  expect(keyInput()).toBeNull()
  expect(button('Rename PEM')!.textContent).toBe('PEM')
  expect(container.querySelector('.account-save-count')?.textContent).not.toBe('1 unsaved change')
})

test('opening the value of a renamed secret keeps the new key', async () => {
  noted()
  await renderFolder('production/api')
  await click('Rename PEM')
  await input('Key of PEM', 'PEM_KEY')
  await edit('PEM')
  expect(keyInput()!.value).toBe('PEM_KEY')
  await input('Value of PEM', 'new')
  await submit()
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', newKey: 'PEM_KEY', value: 'new' }] }])
})

test('secret rows hide their icon when the browser turns icons off', async () => {
  localStorage.setItem('keysy-secret-icons', 'off')
  noted()
  await renderFolder('production/api')
  expect(container.querySelector('.secret-key')).not.toBeNull()
  expect(container.querySelector('.secret-key-icon')).toBeNull()
})

test('secret rows hide their icons when another tab turns icons off', async () => {
  await renderFolder('production/api')
  expect(container.querySelector('.secret-key-icon')).not.toBeNull()
  const key = 'keysy-secret-icons'
  browser.localStorage.setItem(key, 'off')
  await act(() => { browser.dispatchEvent(new browser.StorageEvent('storage', { key })) })
  expect(container.querySelectorAll('.secret-key-icon')).toHaveLength(0)
})

const keyDown = (label: string, init: { key: string; shiftKey?: boolean; isComposing?: boolean; keyCode?: number }) => act(async () => {
  container.querySelector(`[aria-label="${label}"]`)!.dispatchEvent(new browser.KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }) as never)
  await settle()
})

test('Enter saves from a field, but Shift+Enter and text composition do not', async () => {
  respondToSave(() => Promise.resolve(new Response(null, { status: 204 })))
  await renderFolder('production/api')
  await edit('PEM')
  await input('Value of PEM', 'line 3')
  await keyDown('Value of PEM', { key: 'Enter', shiftKey: true })
  await keyDown('Value of PEM', { key: 'Enter', isComposing: true })
  await keyDown('Value of PEM', { key: 'Enter', keyCode: 229 })
  expect(saves()).toEqual([])
  await keyDown('Value of PEM', { key: 'Enter' })
  expect(saves()).toEqual([{ folder: 'production/api', changes: [{ key: 'PEM', value: 'line 3' }] }])
})

const createButton = () => textButton('Create secret')!

async function shortcut(init: Record<string, unknown> = {}, target: Element = document.body) {
  const event = new browser.KeyboardEvent('keydown', { key: 'N', shiftKey: true, bubbles: true, cancelable: true, ...init })
  await act(async () => { target.dispatchEvent(event as never); await settle() })
  return event.defaultPrevented
}

const drafts = () => container.querySelectorAll('.secret-draft').length

for (const folder of ['', 'production', 'production/api']) test(`Shift+N on "${folder || '/'}" opens a blank row and focuses Key`, async () => {
  await renderFolder(folder)
  expect(createButton().getAttribute('aria-keyshortcuts')).toBe('Shift+N')
  expect(await shortcut()).toBe(true)
  const field = container.querySelector<HTMLInputElement>('.secret-draft input')!
  expect(document.activeElement).toBe(field)
  expect(field.value).toBe('')
  expect(drafts()).toBe(1)
})

test('Shift+N opens a row from the empty state', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json([])))
  await renderFolder('')
  await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Remove new secret"]')?.click() })
  expect(drafts()).toBe(0)
  await shortcut()
  expect(drafts()).toBe(1)
})

for (const [name, init] of [['meta', { metaKey: true }], ['ctrl', { ctrlKey: true }], ['alt', { altKey: true }], ['repeat', { repeat: true }], ['composing', { isComposing: true }], ['no shift', { key: 'n', shiftKey: false }], ['another key', { key: 'M' }]] as const) test(`Shift+N ignores ${name}`, async () => {
  await renderFolder('production/api')
  expect(await shortcut(init)).toBe(false)
  expect(drafts()).toBe(0)
})

test('Shift+N ignores a handled event', async () => {
  await renderFolder('production/api')
  const handle = (event: Event) => event.preventDefault()
  document.body.addEventListener('keydown', handle)
  await shortcut()
  document.body.removeEventListener('keydown', handle)
  expect(drafts()).toBe(0)
})

for (const markup of ['<input>', '<textarea></textarea>', '<select></select>', '<div contenteditable="true"><span></span></div>']) test(`Shift+N ignores typing in ${markup}`, async () => {
  await renderFolder('production/api')
  const host = document.createElement('div')
  host.innerHTML = markup
  document.body.append(host)
  expect(await shortcut({}, host.querySelector('span') ?? host.firstElementChild!)).toBe(false)
  expect(drafts()).toBe(0)
})

test('Shift+N ignores an open dialog', async () => {
  await renderFolder('production/api')
  const dialog = document.createElement('dialog')
  dialog.setAttribute('open', '')
  document.body.append(dialog)
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(0)
})

test('Shift+N ignores an open popover menu', async () => {
  await renderFolder('production/api')
  const query = document.querySelector.bind(document)
  document.querySelector = ((selector: string) => selector.includes(':popover-open') ? document.body : query(selector)) as typeof document.querySelector
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(0)
})

test('Shift+N ignores a disabled Create secret button', async () => {
  respondToSave(() => new Promise<Response>(() => {}))
  await renderFolder('production/api')
  await press('Create secret')
  await input('Key of new secret', 'NEW_KEY')
  await submit()
  expect(createButton().disabled).toBe(true)
  expect(createButton().hasAttribute('data-tooltip')).toBe(false)
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(1)
})

test('Shift+N stops after unmount', async () => {
  await renderFolder('production/api')
  await act(() => root.render(null))
  expect(await shortcut()).toBe(false)
})

test('Create secret shows its keys in a tooltip that Escape dismisses', async () => {
  await renderFolder('production/api')
  expect(createButton().getAttribute('data-tooltip')).toBe('Create secret  ⇧N')
  expect(createButton().getAttribute('aria-label')).toBe('Create secret')
  await act(() => { document.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }) as never) })
  expect(createButton().hasAttribute('data-tooltip-dismissed')).toBe(true)
})

test('shortcuts that are off disable the shortcut and the tooltip', async () => {
  browser.localStorage.setItem('keysy-keyboard-shortcuts', 'off')
  await renderFolder('production/api')
  expect(createButton().hasAttribute('data-tooltip')).toBe(false)
  expect(createButton().hasAttribute('aria-keyshortcuts')).toBe(false)
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(0)
})

test('another tab turning shortcuts off disables the shortcut and the tooltip', async () => {
  await renderFolder('production/api')
  expect(createButton().getAttribute('aria-keyshortcuts')).toBe('Shift+N')
  expect(createButton().hasAttribute('data-tooltip')).toBe(true)
  const key = 'keysy-keyboard-shortcuts'
  browser.localStorage.setItem(key, 'off')
  await act(() => { browser.dispatchEvent(new browser.StorageEvent('storage', { key })) })
  expect(createButton().hasAttribute('data-tooltip')).toBe(false)
  expect(createButton().hasAttribute('aria-keyshortcuts')).toBe(false)
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(0)
})

test('Shift+N does nothing while secrets are selected', async () => {
  await renderFolder('production/api')
  await press('Select')
  expect(await shortcut()).toBe(false)
  expect(drafts()).toBe(0)
})
