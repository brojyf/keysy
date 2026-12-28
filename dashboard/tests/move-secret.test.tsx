import { notifyManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

await import('./setup')
const { CurrentUserContext } = await import('../src/components/current-user')
const { default: FolderSecrets } = await import('../src/components/folder-secrets')
const { default: MovedSecretProvider } = await import('../src/components/moved-secret-provider')

let browser: Window
let root: Root
let container: HTMLDivElement
let client: QueryClient
let folders: { folder: string; keys: string[]; updatedAt: string; details?: Record<string, { note?: string; expiresOn?: string }> }[]
let respondToMove: ((url: string) => Promise<Response>) | null
let moves: unknown[]
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
const onSignedOut = mock(() => {})
const folder = (path: string, ...keys: string[]) => ({ folder: path, keys, updatedAt: '2025-01-01T00:00:00Z' })

beforeEach(() => {
  notifyManager.setScheduler(queueMicrotask)
  process.env.VITE_API_URL = 'https://api.keysy.net'
  folders = [folder('production/api', 'API_KEY', 'PEM'), folder('production/web', 'PEM'), folder('production/worker', 'OTHER'), folder('staging', 'OTHER')]
  respondToMove = null
  moves = []
  onSignedOut.mockClear()
  globalThis.fetch = mock(async (url: string, init?: RequestInit) => {
    const { pathname } = new URL(url)
    if (pathname === '/v0/auth/refresh') return new Response(null, { status: 401 })
    if (pathname === '/v0/orgs/org-1/secrets') return Response.json(folders)
    if (pathname === '/v0/orgs/org-1/secrets/value') return Response.json({ value: 'value' })
    if (pathname === '/v0/orgs/org-1/secrets/move') {
      const body = JSON.parse(init!.body as string) as { keys: string[]; folder: string; toFolder: string }
      moves.push(body)
      if (respondToMove) return respondToMove(url)
      folders = folders.map((item) => item.folder === body.folder ? { ...item, keys: item.keys.filter((key) => !body.keys.includes(key)) } : item)
      if (!folders.some((item) => item.folder === body.toFolder)) folders.push(folder(body.toFolder))
      folders = folders.map((item) => item.folder === body.toFolder ? { ...item, keys: [...item.keys, ...body.keys].sort() } : item)
      return new Response(null, { status: 204 })
    }
    throw new Error(`Unexpected request ${url}`)
  }) as unknown as typeof fetch
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
  Object.assign(browser.HTMLElement.prototype, { hidePopover: () => {} })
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

const settle = () => new Promise((resolve) => setTimeout(resolve, 10))

async function renderFolder(path = 'production/api', selected = organization) {
  const currentUser = { user, organizations: [selected], organization: selected, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><MovedSecretProvider><FolderSecrets folder={path} /></MovedSecretProvider></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(settle)
}

const dialog = () => [...container.querySelectorAll('dialog')].find((item) => item.querySelector('h2')?.textContent?.startsWith('Move '))
const button = (text: string, scope: Element = container) => [...scope.querySelectorAll('button')].find((item) => item.textContent === text)!
const menu = (key: string) => container.querySelector<HTMLDivElement>(`#secret-menu-${key}`)!
const click = (element: HTMLElement) => act(async () => { element.click(); await settle() })
const openMove = (key: string) => click(button('Move', menu(key)))
const search = () => dialog()!.querySelector<HTMLInputElement>('[role="combobox"]')!
const options = () => [...dialog()!.querySelectorAll('[role="option"]')].map((item) => item.textContent)
const option = (path: string) => [...dialog()!.querySelectorAll<HTMLLIElement>('[role="option"]')].find((item) => item.querySelector('span')!.textContent === path)!
const moveButton = () => button('Move', dialog()!.querySelector('.dialog-actions')!)
const bar = () => container.querySelector('.secret-moved-bar')
const keys = () => [...container.querySelectorAll('.secret-key .secret-toggle')].map((cell) => cell.textContent)

async function type(field: Element, value: string) {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value')!.set!.call(field, value)
  await act(() => { field.dispatchEvent(new browser.Event('input', { bubbles: true }) as never) })
}

const press = (key: string) => act(async () => { search().dispatchEvent(new browser.KeyboardEvent('keydown', { key, bubbles: true }) as never); await settle() })

async function move(key: string, to: string) {
  await openMove(key)
  await type(search(), to)
  await click(moveButton())
}

test('a saved row has a menu with Move and Delete', async () => {
  await renderFolder()
  const trigger = container.querySelector('[aria-label="More actions for API_KEY"]')!
  expect(trigger.getAttribute('popovertarget')).toBe('secret-menu-API_KEY')
  expect([...menu('API_KEY').querySelectorAll('button')].map((item) => item.textContent)).toEqual(['Move', 'Delete'])
  await click(button('Delete', menu('API_KEY')))
  expect(container.querySelector('[aria-label="Undo delete API_KEY"]')).not.toBeNull()
  expect(menu('API_KEY')).toBeNull()
})

test('Move is disabled on a row with an unsaved edit, and a new row keeps its remove button', async () => {
  await renderFolder()
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit API_KEY"]')!)
  expect(button('Move', menu('API_KEY')).disabled).toBe(false)
  await type(container.querySelector('[aria-label="Value of API_KEY"]')!, 'changed')
  expect(button('Move', menu('API_KEY')).disabled).toBe(true)
  await click(button('Create secret'))
  expect(container.querySelector('[aria-label="Remove new secret"]')).not.toBeNull()
})

test('the dialog opens folders, shows the current one, and reports no match', async () => {
  await renderFolder()
  await openMove('API_KEY')
  expect(dialog()!.open).toBe(true)
  expect(document.activeElement).toBe(search())
  expect(options()).toEqual(['production', 'staging'])
  expect(moveButton().disabled).toBe(true)
  await click(option('production'))
  expect(search().value).toBe('production/')
  expect(options()).toEqual(['production/apiCurrent folder', 'production/web', 'production/worker'])
  await click(option('production/api'))
  expect(moveButton().disabled).toBe(true)
  await click(dialog()!.querySelector<HTMLButtonElement>('[aria-label="Clear search"]')!)
  expect(options()).toEqual(['production', 'staging'])
  await type(search(), 'zzz')
  expect(dialog()!.querySelector('.move-targets-empty')?.textContent).toBe('No folders match “zzz”')
  await type(search(), 'production/worker')
  expect(option('production/worker').getAttribute('aria-selected')).toBe('true')
  expect(moveButton().disabled).toBe(false)
})

test('arrow keys skip the current folder, and Enter chooses and then moves', async () => {
  await renderFolder()
  await openMove('API_KEY')
  await type(search(), 'production/')
  await press('ArrowDown')
  expect(search().getAttribute('aria-activedescendant')).toBe(option('production/web').id)
  await press('ArrowDown')
  await press('Enter')
  expect(option('production/worker').getAttribute('aria-selected')).toBe('true')
  expect(moves).toEqual([])
  await press('Enter')
  expect(moves).toEqual([{ keys: ['API_KEY'], folder: 'production/api', toFolder: 'production/worker' }])
})

test('a folder that already has the key cannot be chosen for the move', async () => {
  await renderFolder()
  await openMove('PEM')
  await type(search(), 'production/web')
  expect(dialog()!.querySelector('.dialog-error')?.textContent).toBe('production/web already has PEM.')
  expect(moveButton().disabled).toBe(true)
})

test('errors stay in the open dialog', async () => {
  await renderFolder()
  respondToMove = async () => Response.json({ error: { code: 'FOLDER_NOT_FOUND', message: 'The target folder no longer exists. Reload and try again.' } }, { status: 409 })
  await move('API_KEY', 'staging')
  const error = () => dialog()!.querySelector('.dialog-error')?.textContent
  expect(error()).toBe('The target folder no longer exists.')
  respondToMove = async () => new Response(null, { status: 500, headers: { 'X-Request-ID': 'request-1' } })
  await click(moveButton())
  expect(error()).toBe("Couldn't move the secret. Try again.")
  expect(dialog()!.querySelector('code')?.textContent).toBe('request-1')
  respondToMove = async () => { throw new Error('offline') }
  await click(moveButton())
  expect(error()).toBe("Couldn't reach Keysy")
  expect(dialog()!.open).toBe(true)
  expect(bar()).toBeNull()
})

test.each([
  [403, 'SECRETS_FORBIDDEN', 'Only the Owner and Admins can change secrets.'],
  [409, 'SECRET_KEY_EXISTS', 'The target folder already has this key.'],
  [409, 'PARENT_HAS_SECRETS', 'A parent folder holds secrets, so it cannot have subfolders.'],
  [404, 'SECRET_NOT_FOUND', 'This secret is no longer in the folder.'],
  [409, 'FOLDER_HAS_SUBFOLDERS', 'The target folder has subfolders, so it cannot hold secrets.'],
])('Move shows dashboard copy for %i %s', async (status, code, message) => {
  await renderFolder()
  respondToMove = async () => Response.json({ error: { code, message: 'API message' } }, { status })
  await move('API_KEY', 'staging')
  expect(dialog()!.querySelector('.dialog-error')?.textContent).toBe(message)
})

test.each([[422, 'UNKNOWN'], [500, 'SECRET_KEY_EXISTS']])('Move shows the generic error and Request ID for %i %s', async (status, code) => {
  await renderFolder()
  respondToMove = async () => Response.json({ error: { code, message: 'API message' } }, { status, headers: { 'X-Request-ID': 'request-1' } })
  await move('API_KEY', 'staging')
  expect(dialog()!.querySelector('.dialog-error')?.textContent).toBe("Couldn't move the secret. Try again.")
  expect(dialog()!.querySelector('code')?.textContent).toBe('request-1')
})

test('the buttons are disabled while the move runs', async () => {
  await renderFolder()
  respondToMove = () => new Promise<Response>(() => {})
  await move('API_KEY', 'staging')
  expect(moveButton().disabled).toBe(true)
  expect(button('Cancel', dialog()!).disabled).toBe(true)
})

test('a move removes the row, keeps other drafts, and can be undone', async () => {
  await renderFolder()
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit PEM"]')!)
  await type(container.querySelector('[aria-label="Value of PEM"]')!, 'draft')
  await move('API_KEY', 'staging')
  expect(dialog()).toBeUndefined()
  expect(keys()).toEqual([])
  expect(container.querySelector<HTMLTextAreaElement>('[aria-label="Value of PEM"]')!.value).toBe('draft')
  expect(bar()!.querySelector('code.confirm-phrase')?.textContent).toBe('API_KEY')
  expect(bar()!.textContent).toBe('Moved API_KEY to stagingUndo')
  expect(container.querySelector('.moved-secret-announcement')?.textContent).toBe('Moved API_KEY to staging')
  expect(bar()!.nextElementSibling?.querySelector('.account-save-count')?.textContent).toBe('1 unsaved change')
  await click(button('Undo', bar()!))
  expect(moves[1]).toEqual({ keys: ['API_KEY'], folder: 'staging', toFolder: 'production/api' })
  expect(bar()!.textContent).toBe('Moved API_KEY back to production/api')
  expect(keys()).toEqual(['API_KEY'])
})

test.each([
  ['rejection', () => Response.json({ error: { code: 'SECRET_KEY_EXISTS', message: 'API message' } }, { status: 409 }), 'Could not undo the move. The target folder already has this key.', null],
  ['server error with Request ID', () => new Response(null, { status: 500, headers: { 'X-Request-ID': 'undo-1' } }), 'Could not undo the move', 'undo-1'],
  ['server error without Request ID', () => new Response(null, { status: 500 }), 'Could not undo the move', null],
  ['network error', (): Response => { throw new Error('offline') }, "Couldn't reach Keysy", null],
])('an Undo %s shows and announces the failure', async (_name, respond, message, requestId) => {
  await renderFolder()
  await move('API_KEY', 'staging')
  respondToMove = async () => respond()
  await click(button('Undo', bar()!))
  expect(bar()!.textContent).toBe(requestId ? `${message}Request ID${requestId}` : message)
  expect(bar()!.querySelector('.request-id code')?.textContent ?? null).toBe(requestId)
  expect(bar()!.querySelector('[role="status"]')).toBeNull()
  expect(container.querySelector('.moved-secret-announcement')?.textContent).toBe(requestId ? `${message}. Request ID ${requestId}` : message)
})

test('Undo clears the bar and announcement when the session has ended', async () => {
  await renderFolder()
  await move('API_KEY', 'staging')
  respondToMove = async () => new Response(null, { status: 401 })
  await click(button('Undo', bar()!))
  expect(onSignedOut).toHaveBeenCalledTimes(1)
  expect(Boolean(bar())).toBe(false)
  expect(container.querySelector('.moved-secret-announcement')?.textContent).toBe('')
})

test('after the last key moves, the bar stays and Undo still works', async () => {
  folders = [folder('production/api', 'API_KEY'), folder('staging', 'OTHER')]
  await renderFolder()
  await move('API_KEY', 'staging')
  expect(container.querySelector('.account-table-empty')?.textContent).toBe('No secrets in this folder yet')
  await click(button('Undo', bar()!))
  expect(keys()).toEqual(['API_KEY'])
  expect(bar()!.textContent).toBe('Moved API_KEY back to production/api')
})

test('the bar stays across folders and goes on an organization change', async () => {
  await renderFolder()
  await move('API_KEY', 'staging')
  await renderFolder('staging')
  expect(bar()!.textContent).toBe('Moved API_KEY to stagingUndo')
  await renderFolder('staging', { ...organization, id: 'org-2' })
  await renderFolder('staging')
  expect(bar()).toBeNull()
})

test('the bar closes after 10 seconds, but not while hovered or focused, or after a failed Undo', async () => {
  const originalSetTimeout = globalThis.setTimeout
  const timers = new Map<ReturnType<typeof setTimeout>, () => void>()
  globalThis.setTimeout = ((callback: () => void, delay?: number) => {
    const timer = originalSetTimeout(callback, delay)
    if (delay === 10_000) timers.set(timer, callback)
    return timer
  }) as typeof setTimeout
  const originalClearTimeout = globalThis.clearTimeout
  globalThis.clearTimeout = ((timer: ReturnType<typeof setTimeout>) => { timers.delete(timer); originalClearTimeout(timer) }) as typeof clearTimeout
  try {
    await renderFolder()
    await move('API_KEY', 'staging')
    expect(document.activeElement).toBe(button('Undo', bar()!))
    expect(timers.size).toBe(0)
    await act(() => button('Undo', bar()!).blur())
    expect(timers.size).toBe(1)
    await act(() => { bar()!.dispatchEvent(new browser.PointerEvent('pointerover', { bubbles: true }) as never) })
    expect(timers.size).toBe(0)
    await act(() => { bar()!.dispatchEvent(new browser.PointerEvent('pointerout', { bubbles: true }) as never) })
    expect(timers.size).toBe(1)
    await act(() => [...timers.values()][0]())
    expect(bar()).toBeNull()
    await move('PEM', 'staging')
    respondToMove = async () => new Response(null, { status: 500, headers: { 'X-Request-ID': 'undo-1' } })
    await click(button('Undo', bar()!))
    expect(bar()!.querySelector('.request-id code')?.textContent).toBe('undo-1')
    expect(timers.size).toBe(0)
    await click(bar()!.querySelector<HTMLButtonElement>('[aria-label="Close"]')!)
    expect(Boolean(bar())).toBe(false)
    expect(container.querySelector('.moved-secret-announcement')?.textContent).toBe('')
  } finally { Object.assign(globalThis, { setTimeout: originalSetTimeout, clearTimeout: originalClearTimeout }) }
})

test('Move is disabled while the key has an unsaved note, and enabled again without it', async () => {
  await renderFolder()
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit note of API_KEY"]')!)
  expect(button('Move', menu('API_KEY')).disabled).toBe(false)
  await type(container.querySelector('[aria-label="Note of API_KEY"]')!, 'Main key')
  expect(button('Move', menu('API_KEY')).disabled).toBe(true)
  expect(button('Move', menu('PEM')).disabled).toBe(false)
  await type(container.querySelector('[aria-label="Note of API_KEY"]')!, '')
  expect(button('Move', menu('API_KEY')).disabled).toBe(false)
})

test('Move is disabled while an open value row has an unsaved note', async () => {
  await renderFolder()
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit API_KEY"]')!)
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit note of API_KEY"]')!)
  await type(container.querySelector('[aria-label="Note of API_KEY"]')!, 'Main key')
  expect(button('Move', menu('API_KEY')).disabled).toBe(true)
})

test('Move is disabled while the key has an unsaved rename', async () => {
  await renderFolder()
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Rename API_KEY"]')!)
  await type(container.querySelector('[aria-label="Key of API_KEY"]')!, 'NEW_KEY')
  expect(button('Move', menu('API_KEY')).disabled).toBe(true)
})

test('an empty folder that has subfolders opens and cannot be the target', async () => {
  folders = [folder('production'), folder('production/api', 'OTHER'), folder('staging', 'API_KEY')]
  await renderFolder('staging')
  await openMove('API_KEY')
  await type(search(), 'production')
  expect(moveButton().disabled).toBe(true)
  await click(option('production'))
  expect(search().value).toBe('production/')
  expect(options()).toEqual(['production/api'])
  expect(moveButton().disabled).toBe(true)
})

test('Undo is disabled while the moved key has an unsaved change in the open folder', async () => {
  await renderFolder()
  await move('API_KEY', 'staging')
  await renderFolder('staging')
  const undo = () => button('Undo', bar()!)
  expect(undo().disabled).toBe(false)
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit API_KEY"]')!)
  await type(container.querySelector('[aria-label="Value of API_KEY"]')!, 'changed')
  expect(undo().disabled).toBe(true)
  await click(button('Discard'))
  expect(undo().disabled).toBe(false)
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Edit note of API_KEY"]')!)
  await type(container.querySelector('[aria-label="Note of API_KEY"]')!, 'Main key')
  expect(undo().disabled).toBe(true)
  await click(button('Discard'))
  await click(button('Delete', menu('API_KEY')))
  expect(undo().disabled).toBe(true)
  expect(moves).toHaveLength(1)
})

test('focus goes to Undo after a move', async () => {
  await renderFolder()
  await move('API_KEY', 'staging')
  expect(document.activeElement === button('Undo', bar()!)).toBe(true)
})

test.each([
  ['new draft', 'production/api', 'API_KEY'],
  ['path draft', 'production', 'api/API_KEY'],
])('Undo is disabled while a %s would take the source key', async (_name, path, key) => {
  await renderFolder()
  await move('API_KEY', 'staging')
  await renderFolder(path)
  const undo = () => button('Undo', bar()!)
  await click(button('Create secret'))
  expect(undo().disabled).toBe(false)
  await type(container.querySelector('[aria-label="Key of new secret"]')!, key)
  expect(undo().disabled).toBe(true)
  await click(container.querySelector<HTMLButtonElement>(`[aria-label="Remove ${key}"]`)!)
  expect(undo().disabled).toBe(false)
})

test('Undo is disabled while a rename would take the source key', async () => {
  await renderFolder()
  await move('API_KEY', 'staging')
  const undo = () => button('Undo', bar()!)
  expect(undo().disabled).toBe(false)
  await click(container.querySelector<HTMLButtonElement>('[aria-label="Rename PEM"]')!)
  await type(container.querySelector('[aria-label="Key of PEM"]')!, 'API_KEY')
  expect(undo().disabled).toBe(true)
  await click(button('Discard'))
  expect(undo().disabled).toBe(false)
})
