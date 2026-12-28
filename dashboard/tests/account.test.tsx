import { setRouterMock } from './setup'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'

let currentPathname = '/account'
const routerPush = mock(() => {})


const { CurrentUserContext } = await import('../src/components/current-user')

const { default: AccountLayout } = await import('../src/components/account-shell')
const GeneralPage = (await import('../src/routes/account/index')).Route.options.component!
const OrganizationsPage = (await import('../src/routes/account/organizations')).Route.options.component!
const SessionsPage = (await import('../src/routes/account/sessions')).Route.options.component!

let browser: Window
let root: Root
let container: HTMLDivElement
const organizations = [{ id: 'org-1', name: 'platform', role: 'developer' as const, memberCount: 12 }, { id: 'org-2', name: 'marketing-site', role: 'admin' as const, memberCount: 4 }, { id: 'org-3', name: 'z-owner', role: 'owner' as const, memberCount: 1 }]
const user = { id: 'user-id', email: 'member@example.com', displayName: 'Test Member', agentAutoApply: false, memberships: [] }
const { testLoadFailed } = await import('./load-failed-cases')
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
const originalAuthURL = process.env.VITE_AUTH_URL
let request: ReturnType<typeof mock>
let onUserChange: ReturnType<typeof mock>
let onSignedOut: ReturnType<typeof mock>
let onSignOutRequest: ReturnType<typeof mock>

beforeEach(() => {
  setRouterMock(() => currentPathname, ({ to }) => routerPush(to))
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  request = mock(() => Promise.resolve(Response.json(user)))
  onUserChange = mock(() => {})
  onSignedOut = mock(() => {})
  onSignOutRequest = mock(() => {})
  routerPush.mockClear()
  globalThis.fetch = request
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(browser.HTMLElement.prototype, { hidePopover() {} })
  Object.assign(globalThis, { window: browser, document: browser.document, localStorage: browser.localStorage, IS_REACT_ACT_ENVIRONMENT: true })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(() => root.unmount())
  globalThis.fetch = originalFetch
  if (originalAPIURL === undefined) delete process.env.VITE_API_URL
  else process.env.VITE_API_URL = originalAPIURL
  if (originalAuthURL === undefined) delete process.env.VITE_AUTH_URL
  else process.env.VITE_AUTH_URL = originalAuthURL
  await browser.happyDOM.close()
})

async function renderAccount(pathname: string, page: ReactNode, sessionUser = user, accountOrganizations = organizations) {
  currentPathname = pathname
  await act(async () => root.render(<CurrentUserContext.Provider value={{ user: sessionUser, organizations: accountOrganizations, organization: accountOrganizations[0], createOrganization: async () => null, deleteOrganization: async () => null, onUserChange, onSignedOut, onSignOutRequest }}><QueryClientProvider client={new QueryClient()}><AccountLayout>{page}</AccountLayout></QueryClientProvider></CurrentUserContext.Provider>))
}

function text(selector: string) {
  return [...container.querySelectorAll(selector)].map((node) => node.textContent)
}

test('the account sidebar links to each account page and marks the current one', async () => {
  await renderSessions()
  const links = [...container.querySelectorAll<HTMLAnchorElement>('nav[aria-label="Account"] a')]
  expect(links.map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
    ['General', '/account'],
    ['Organizations', '/account/organizations'],
    ['Sessions', '/account/sessions'],
  ])
  expect(links.filter((link) => link.getAttribute('aria-current') === 'page').map((link) => link.textContent)).toEqual(['Sessions'])
  expect(container.querySelector('h1')?.textContent).toBe('Sessions')
})

for (const width of [320, 375, 700]) test(`account uses stacked navigation and compact organization spacing at ${width}px`, async () => {
  browser.happyDOM.setWindowSize({ width, height: 812 })
  const style = document.createElement('style')
  style.textContent = readFileSync(new URL('../src/components/account.css', import.meta.url), 'utf8')
  document.head.append(style)
  currentPathname = '/account/organizations'
  await act(async () => root.render(
    <CurrentUserContext.Provider value={{ user, organizations: [], organization: undefined, createOrganization: async () => null, deleteOrganization: async () => null, onUserChange, onSignedOut, onSignOutRequest }}>
      <AccountLayout><OrganizationsPage /></AccountLayout>
    </CurrentUserContext.Provider>,
  ))
  const css = (selector: string) => window.getComputedStyle(container.querySelector(selector)!)
  expect(css('.account').flexDirection).toBe('column')
  expect(css('.account-sidebar').width).toBe('auto')
  expect(css('.account-nav').flexDirection).toBe('row')
  expect(css('.account-nav').flexWrap).toBe('wrap')
  expect(css('.account-page').paddingLeft).toBe('16px')
  expect(css('.account-page').paddingRight).toBe('16px')
  expect(css('.account-organizations-empty').paddingLeft).toBe('16px')
  expect(css('.account-organizations-empty').paddingRight).toBe('16px')
  const newOrganization = button('New organization', container.querySelector('.account-page')!)
  expect(newOrganization.textContent).toBe('New organization')
  expect(newOrganization.classList.contains('button-primary')).toBe(true)
})

test('the secret icon switch is on by default and stays off in this browser', async () => {
  Object.assign(globalThis, { localStorage: browser.localStorage })
  await renderAccount('/account', <GeneralPage />)
  const toggle = () => container.querySelector<HTMLButtonElement>('[aria-label="Show secret icons"]')!
  expect(toggle().getAttribute('aria-checked')).toBe('true')
  await act(() => toggle().click())
  expect(toggle().getAttribute('aria-checked')).toBe('false')
  expect(browser.localStorage.getItem('keysy-secret-icons')).toBe('off')
  await act(() => toggle().click())
  expect(browser.localStorage.getItem('keysy-secret-icons')).toBeNull()
})

test('General shows the session profile', async () => {
  await renderAccount('/account', <GeneralPage />)
  expect(container.querySelector('h1')?.textContent).toBe('General')
  expect(text('.account-sections h2')).toEqual(['Profile', 'Preferences', 'Danger zone'])
  expect(text('dt')).toEqual(['Name', 'Email', 'Sign-in method', 'Theme', 'Show secret icons', 'Use keyboard shortcuts', 'Apply agent changes automatically', 'Sign out of this device', 'Delete account'])
  expect(text('dd').slice(0, 3)).toEqual(['', 'member@example.com', 'Google'])
  expect(input().value).toBe('Test Member')
  expect(container.querySelector('.account-save-bar [role="status"]')).toBeNull()
  const controls = [...container.querySelectorAll<HTMLButtonElement>('.account-sections button')]
  expect(controls.length).toBeGreaterThan(0)
  expect(controls.filter((button) => !button.disabled).map((button) => button.getAttribute('aria-label') ?? button.textContent)).toEqual(['System', 'Light', 'Dark', 'Show secret icons', 'Use keyboard shortcuts', 'Apply agent changes automatically', 'Sign out', 'Delete'])
  expect([...container.querySelectorAll('[role="switch"]')].map((toggle) => toggle.getAttribute('aria-checked'))).toEqual(['true', 'true', 'false'])
  expect(container.querySelector('[aria-pressed="true"]')?.getAttribute('aria-label')).toBe('System')
})

function tableRows() {
  return [...container.querySelectorAll('tbody tr')].map((row) => [...row.querySelectorAll('td')].map((cell) => cell.textContent))
}

async function search(value: string) {
  const field = container.querySelector<HTMLInputElement>('input')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(field, value)
    field.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}

function headerSort(name: string) {
  return [...container.querySelectorAll<HTMLTableCellElement>('th')].find((cell) => cell.textContent === name)!
}

test('General shows sign out and delete rows in order in the Danger zone', async () => {
  await renderAccount('/account', <GeneralPage />)
  expect(text('.account-sections h2')).toEqual(['Profile', 'Preferences', 'Danger zone'])
  expect(text('.account-sections section:last-of-type dt')).toEqual(['Sign out of this device', 'Delete account'])
  const signOut = button('Sign out', container.querySelector('.account-sections')!)
  expect(signOut.textContent).toBe('Sign out')
  expect(signOut.classList.contains('button-danger-outline')).toBe(true)
  expect(button('Delete', container.querySelector('.account-sections')!).classList.contains('button-danger-outline')).toBe(true)
  await act(async () => signOut.click())
  expect(onSignOutRequest).toHaveBeenCalledTimes(1)
  expect(request).not.toHaveBeenCalled()
})

test('Organizations toolbar stays visible for filtered results and opens the create dialog', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  const toolbar = container.querySelector('.account-toolbar')!
  expect([...toolbar.children].map((child) => child.classList.contains('account-search') ? 'search' : child.textContent)).toEqual(['search', 'New organization'])
  const create = button('New organization', toolbar)
  expect(create.classList.contains('button-primary')).toBe(true)
  expect(container.querySelector('.account-table')?.parentElement).toBe(container.querySelector('.account-page'))
  await search('acme')
  expect(tableRows()).toEqual([['No organizations match “acme”']])
  expect(container.querySelector('.account-toolbar')).not.toBeNull()
  expect(button('New organization', container.querySelector('.account-toolbar')!).classList.contains('button-primary')).toBe(true)
  await act(() => create.click())
  const dialog = container.querySelector<HTMLDialogElement>('dialog')!
  expect(dialog.open).toBe(true)
  expect(document.activeElement).toBe(container.querySelector('dialog[open] input.account-name'))
})

test('creating an organization from the list closes and resets the dialog before navigation finishes', async () => {
  const createOrganization = mock(async (name: string) => ({ id: 'org-4', name, role: 'owner' as const, memberCount: 1 }))
  currentPathname = '/account/organizations'
  await act(async () => root.render(<CurrentUserContext.Provider value={{ user, organizations, organization: organizations[0], createOrganization, deleteOrganization: async () => null, onUserChange, onSignedOut, onSignOutRequest }}><AccountLayout><OrganizationsPage /></AccountLayout></CurrentUserContext.Provider>))
  await act(() => button('New organization', container.querySelector('.account-toolbar')!).click())
  const dialog = container.querySelector<HTMLDialogElement>('dialog')!
  const name = container.querySelector<HTMLInputElement>('dialog[open] input.account-name')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(name, 'acme')
    name.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
  const finishExit = holdExitAnimation(dialog)
  const submit = () => name.form!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }))
  await act(async () => submit())
  expect(createOrganization).toHaveBeenCalledTimes(1)
  expect(dialog.hasAttribute('data-closing')).toBe(true)
  await act(async () => submit())
  expect(createOrganization).toHaveBeenCalledTimes(1)
  await act(async () => finishExit())
  expect(dialog.open).toBe(false)
  expect(name.value).toBe('')
})

test('Organizations lists the mock organizations from A to Z', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  expect(text('th')).toEqual(['Organization', 'Role', 'Members', ''])
  expect(tableRows().map((row) => row.slice(0, 3))).toEqual([
    ['marketing-site', 'Admin', '4'],
    ['platform', 'Developer', '12'],
    ['z-owner', 'Owner', '1'],
  ])
  expect(headerSort('Organization').getAttribute('aria-sort')).toBe('ascending')
})

test('the Organization header toggles the sort direction', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  await act(() => headerSort('Organization').querySelector('button')!.click())
  expect(text('tbody td:first-child')).toEqual(['z-owner', 'platform', 'marketing-site'])
  expect(headerSort('Organization').getAttribute('aria-sort')).toBe('descending')
  await act(() => headerSort('Organization').querySelector('button')!.click())
  expect(text('tbody td:first-child')).toEqual(['marketing-site', 'platform', 'z-owner'])
})

test('Organizations search filters the rows and shows a no results row', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  expect(container.querySelector('[aria-label="Clear search"]')).toBeNull()
  await search('PLAT')
  expect(text('tbody td:first-child')).toEqual(['platform'])
  await search('acme')
  expect(tableRows()).toEqual([['No organizations match “acme”']])
  expect(text('th')).toEqual(['Organization', 'Role', 'Members', ''])
  expect(container.querySelector('tbody td')?.getAttribute('colspan')).toBe('4')
})

test('clearing the search restores the rows and keeps focus in the field', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  await search('acme')
  await act(() => container.querySelector<HTMLButtonElement>('[aria-label="Clear search"]')!.click())
  const field = container.querySelector<HTMLInputElement>('input')!
  expect(field.value).toBe('')
  expect(document.activeElement).toBe(field as unknown as Element)
  expect(tableRows()).toHaveLength(3)
})

test('an organization row shows the name as plain text and does not navigate', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  expect(container.querySelector('tbody td:first-child a')).toBeNull()
  await act(() => container.querySelector<HTMLTableCellElement>('tbody td:nth-child(2)')!.click())
  expect(routerPush).not.toHaveBeenCalled()
})

test('the organization row menu links to the dashboard and settings', async () => {
  await renderAccount('/account/organizations', <OrganizationsPage />)
  const more = container.querySelector<HTMLButtonElement>('[aria-label="More actions for marketing-site"]')!
  const menu = document.getElementById(more.getAttribute('popovertarget')!)!
  expect([...menu.querySelectorAll('a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
    ['Dashboard', '/orgs/org-2/secrets'],
    ['Settings', '/orgs/org-2/settings'],
  ])
  await act(() => menu.click())
  await act(() => more.click())
  expect(routerPush).not.toHaveBeenCalled()
})

const minute = 60_000
const apiSessions = () => [
  { id: 'session-old', client: 'cli', device: 'Linux', lastUsedAt: '2025-10-12T09:00:00Z', current: false },
  { id: 'session-current', client: 'web', device: 'Chrome on macOS', lastUsedAt: new Date(Date.now() - 3 * minute).toISOString(), current: true },
  { id: 'session-phone', client: 'web', device: 'Safari on iOS', lastUsedAt: new Date(Date.now() - 125 * minute).toISOString(), current: false },
]

function sessionsAPI(revoke: (init: RequestInit) => Promise<Response> = () => Promise.resolve(new Response(null, { status: 204 }))) {
  let sessions = apiSessions()
  request.mockImplementation((url: string, init: RequestInit = {}) => {
    if (url === 'https://api.keysy.net/v0/me/sessions' && !init.method) return Promise.resolve(Response.json(sessions))
    if (url === 'https://api.keysy.net/v0/me/sessions/session-phone' && init.method === 'DELETE') {
      return revoke(init).then((response) => {
        if (response.status === 204) sessions = sessions.filter(({ id }) => id !== 'session-phone')
        return response
      })
    }
    return Promise.reject(new Error(`Unexpected request ${init.method ?? 'GET'} ${url}`))
  })
}

async function settle() {
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

async function renderSessions() {
  await renderAccount('/account/sessions', <QueryClientProvider client={new QueryClient()}><SessionsPage /></QueryClientProvider>)
  await settle()
}

function sessionsDialog() { return container.querySelector<HTMLDialogElement>('dialog')! }

function sessionRequests() {
  return request.mock.calls.map(([url, init]) => `${(init as RequestInit | undefined)?.method ?? 'GET'} ${url}`)
}

async function openRevoke() {
  const more = container.querySelector<HTMLButtonElement>('[aria-label="More actions for Safari on iOS"]')!
  const menu = document.getElementById(more.getAttribute('popovertarget')!)!
  expect([...menu.querySelectorAll('button')].map((item) => [item.textContent, item.className])).toEqual([['Revoke', 'account-menu-item account-menu-sign-out']])
  await act(() => menu.querySelector('button')!.click())
  expect(sessionsDialog().open).toBe(true)
}

test('Sessions shows the table skeleton while the list loads', async () => {
  request.mockImplementation(() => new Promise<Response>(() => {}))
  await renderSessions()
  expect(container.querySelector('.account-page > .skeleton-sessions')).not.toBeNull()
  expect(container.querySelector('table')).toBeNull()
  expect(container.querySelector('h1')?.textContent).toBe('Sessions')
})

test('Sessions lists API sessions newest first and marks the current one', async () => {
  sessionsAPI()
  await renderSessions()
  expect(request.mock.calls[0][0]).toBe('https://api.keysy.net/v0/me/sessions')
  expect((request.mock.calls[0][1] as RequestInit).credentials).toBe('include')
  expect(text('th')).toEqual(['Client', 'Device', 'Last used', ''])
  expect(tableRows().map((row) => row.slice(0, 3))).toEqual([
    ['Web', 'Chrome on macOS', 'Now'],
    ['Web', 'Safari on iOS', '2 hours ago'],
    ['CLI', 'Linux', 'Oct 12, 2025'],
  ])
  expect(headerSort('Last used').getAttribute('aria-sort')).toBe('descending')
  const rows = [...container.querySelectorAll('tbody tr')]
  expect(rows[0].querySelector('button, [popover]')).toBeNull()
  expect(rows[0].querySelector('.account-session-status')?.textContent).toBe('This session')
  expect([...container.querySelectorAll<HTMLButtonElement>('tbody button.icon-button-square')].map((button) => button.getAttribute('aria-label'))).toEqual([
    'More actions for Safari on iOS',
    'More actions for Linux',
  ])
})

test('the Last used header reverses the sessions', async () => {
  sessionsAPI()
  await renderSessions()
  await act(() => headerSort('Last used').querySelector('button')!.click())
  expect(tableRows().map((row) => row[2])).toEqual(['Oct 12, 2025', '2 hours ago', 'Now'])
  expect(headerSort('Last used').getAttribute('aria-sort')).toBe('ascending')
})

test('Sessions search matches the client or the device', async () => {
  sessionsAPI()
  await renderSessions()
  await search('web')
  expect(tableRows()).toHaveLength(2)
  await search('cli')
  expect(tableRows().map((row) => row[1])).toEqual(['Linux'])
  await search('SAFARI')
  expect(tableRows().map((row) => row[1])).toEqual(['Safari on iOS'])
  await search('acme')
  expect(tableRows()).toEqual([['No sessions match “acme”']])
})

testLoadFailed('Sessions', {
  heading: 'Could not load sessions',
  container: () => container,
  load: async (respond) => { request.mockImplementation(respond); await renderSessions() },
  recover: () => sessionsAPI(),
  expectContent: () => expect(tableRows()).toHaveLength(3),
})

test('a sessions load failure keeps the page and drops the table', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderSessions()
  expect(container.querySelector('h1')?.textContent).toBe('Sessions')
  expect(container.querySelector('.account-sidebar')).not.toBeNull()
  expect(container.querySelector('table, input')).toBeNull()
})

test('an expired session on the sessions list signs out', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderSessions()
  expect(sessionRequests()).toEqual(['GET https://api.keysy.net/v0/me/sessions', 'POST https://auth.keysy.net/v0/auth/refresh'])
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('revoking a session confirms, deletes it, and refetches the list', async () => {
  let finish!: (response: Response) => void
  sessionsAPI(() => new Promise<Response>((resolve) => { finish = resolve }))
  await renderSessions()
  const dialog = sessionsDialog()
  const showModal = dialog.showModal.bind(dialog)
  let openedWith: string | null | undefined
  dialog.showModal = () => {
    openedWith = document.getElementById(dialog.getAttribute('aria-describedby') ?? '')?.textContent
    showModal()
  }
  await openRevoke()
  expect(openedWith).toBe('Safari on iOS will be signed out.')
  expect(sessionsDialog().querySelector('h2')?.textContent).toBe('Revoke session?')
  expect(sessionsDialog().querySelector('p')?.textContent).toBe('Safari on iOS will be signed out.')
  expect(document.getElementById(sessionsDialog().getAttribute('aria-describedby') ?? '')).toBe(sessionsDialog().querySelector('p'))
  expect(button('Revoke', sessionsDialog()).classList.contains('button-danger')).toBe(true)
  await act(async () => button('Revoke', sessionsDialog()).click())
  expect([...sessionsDialog().querySelectorAll('button')].map((item) => [item.textContent, item.disabled])).toEqual([['Cancel', true], ['Revoking...', true]])
  await act(async () => finish(new Response(null, { status: 204 })))
  await settle()
  expect(sessionsDialog().open).toBe(false)
  expect(sessionRequests()).toEqual([
    'GET https://api.keysy.net/v0/me/sessions',
    'DELETE https://api.keysy.net/v0/me/sessions/session-phone',
    'GET https://api.keysy.net/v0/me/sessions',
  ])
  expect(tableRows().map((row) => row[1])).toEqual(['Chrome on macOS', 'Linux'])
})

test('a session that is already gone closes the dialog and refetches the list', async () => {
  sessionsAPI(() => Promise.resolve(Response.json({ error: { code: 'SESSION_NOT_FOUND', message: 'This session was not found. Refresh the page and try again.' } }, { status: 404 })))
  await renderSessions()
  await openRevoke()
  await act(async () => button('Revoke', sessionsDialog()).click())
  await settle()
  expect(sessionsDialog().open).toBe(false)
  expect(sessionRequests()).toEqual([
    'GET https://api.keysy.net/v0/me/sessions',
    'DELETE https://api.keysy.net/v0/me/sessions/session-phone',
    'GET https://api.keysy.net/v0/me/sessions',
  ])
})

for (const [status, body, message] of [
  [409, { error: { code: 'CURRENT_SESSION', message: 'You cannot revoke the session you are using. Sign out instead.' } }, 'You cannot revoke the session you are using. Sign out instead.'],
  [500, null, 'Could not revoke the session. Try again.'],
] as const) test(`a ${status} revoke response shows its message in the dialog`, async () => {
  sessionsAPI(() => Promise.resolve(body ? Response.json(body, { status }) : new Response(null, { status })))
  await renderSessions()
  await openRevoke()
  await act(async () => button('Revoke', sessionsDialog()).click())
  expect(sessionsDialog().open).toBe(true)
  const alert = sessionsDialog().querySelector('[role="alert"]')!
  expect(alert.textContent).toBe(message)
  expect(alert.className).toBe('dialog-error')
  expect([...sessionsDialog().querySelectorAll('button')].map((item) => item.disabled)).toEqual([false, false])
  expect(tableRows()).toHaveLength(3)
  await act(async () => button('Cancel', sessionsDialog()).click())
  await openRevoke()
  expect(sessionsDialog().querySelector('[role="alert"]')).toBeNull()
})

function input() { return container.querySelector<HTMLInputElement>('input')! }
function button(label: string, scope: ParentNode = container) {
  const matches = [...scope.querySelectorAll<HTMLButtonElement>('button')].filter((item) => item.getAttribute('aria-label') === label || item.textContent?.trim() === label)
  if (matches.length !== 1) throw new Error(`Expected one button named "${label}", found ${matches.length}`)
  return matches[0]!
}
async function edit(value: string) {
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(input(), value)
    input().dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}

test('editing, discarding, and restoring the name controls the save bar', async () => {
  await renderAccount('/account', <GeneralPage />)
  await edit('New Name')
  expect(container.querySelector('.account-save-bar [role="status"]')?.textContent).toBe('1 unsaved change')
  await act(() => button('Discard').click())
  expect(input().value).toBe(user.displayName)
  expect(container.querySelector('.account-save-bar [role="status"]')).toBeNull()
  await edit('Changed')
  await edit('  Test Member  ')
  expect(container.querySelector('.account-save-bar [role="status"]')).toBeNull()
  await edit('Changed')
  await edit('Test Member')
  expect(container.querySelector('.account-save-bar [role="status"]')).toBeNull()
})

function deleteAccountDialog() { return container.querySelector<HTMLDialogElement>('dialog')! }

async function openDeleteAccount(accountOrganizations = organizations.filter((organization) => organization.role !== 'owner')) {
  await renderAccount('/account', <GeneralPage />, user, accountOrganizations)
  await act(() => button('Delete', container.querySelector('.account-sections')!).click())
  expect(deleteAccountDialog().open).toBe(true)
}

async function confirmDeleteAccount(value: string) {
  const field = deleteAccountDialog().querySelector<HTMLInputElement>('input')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(field, value)
    field.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}

test('Delete opens a dialog that needs the email typed to confirm', async () => {
  await openDeleteAccount()
  expect(deleteAccountDialog().querySelector('h2')?.textContent).toBe('Delete account?')
  expect(deleteAccountDialog().querySelector('p')?.textContent).toBe('You’ll leave every organization. This can’t be undone.')
  expect(document.getElementById(deleteAccountDialog().getAttribute('aria-describedby') ?? '')).toBe(deleteAccountDialog().querySelector('p'))
  expect(deleteAccountDialog().querySelector('label')?.textContent).toBe('Type member@example.com to confirm')
  expect(deleteAccountDialog().querySelector('label code.confirm-phrase')?.textContent).toBe('member@example.com')
  expect(button('Delete account', deleteAccountDialog()).classList.contains('button-danger')).toBe(true)
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(true)
  await confirmDeleteAccount('member@example')
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(true)
  await confirmDeleteAccount('member@example.com')
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(false)
  expect(request).not.toHaveBeenCalled()
})

test('confirming account deletion deletes the account, signs out, and opens the account deleted page', async () => {
  let finish!: (response: Response) => void
  request.mockImplementation((url: string) => url === 'https://api.keysy.net/v0/me'
    ? new Promise<Response>((resolve) => { finish = resolve })
    : Promise.resolve(new Response(null, { status: 204 })))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  expect([...deleteAccountDialog().querySelectorAll('button')].map((item) => [item.textContent, item.disabled])).toEqual([['Cancel', true], ['Deleting...', true]])
  expect(onSignedOut).not.toHaveBeenCalled()
  await act(async () => finish(new Response(null, { status: 204 })))
  await settle()
  expect(request.mock.calls.map(([url, init]) => `${(init as RequestInit).method} ${url}`)).toEqual([
    'DELETE https://api.keysy.net/v0/me',
    'POST https://auth.keysy.net/v0/auth/logout',
  ])
  expect(browser.location.pathname).toBe('/account-deleted')
})

test('account deletion opens the account deleted page even when logout fails', async () => {
  request.mockImplementation((url: string) => Promise.resolve(new Response(null, { status: url === 'https://api.keysy.net/v0/me' ? 204 : 503 })))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  await settle()
  expect(browser.location.pathname).toBe('/account-deleted')
})

for (const [outcome, deleteResponse] of [
  ['a lost response', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a 503', () => Promise.resolve(new Response(null, { status: 503 }))],
] as const) test(`after ${outcome}, a scheduled deletion from GET /v0/me opens the account deleted page`, async () => {
  request.mockImplementation((url: string, init: RequestInit) => {
    if (url !== 'https://api.keysy.net/v0/me') return Promise.resolve(new Response(null, { status: 204 }))
    return init.method === 'DELETE' ? deleteResponse() : Promise.resolve(Response.json({ ...user, purgeAt: '2026-12-16T12:00:00Z' }))
  })
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  await settle()
  expect(request.mock.calls.map(([url, init]) => `${(init as RequestInit).method ?? 'GET'} ${url}`)).toEqual([
    'DELETE https://api.keysy.net/v0/me',
    'GET https://api.keysy.net/v0/me',
    'POST https://auth.keysy.net/v0/auth/logout',
  ])
  expect(browser.location.pathname).toBe('/account-deleted')
})

test('after a lost response, an account without a scheduled deletion shows the error', async () => {
  request.mockImplementation((_url: string, init: RequestInit) => init.method === 'DELETE' ? Promise.reject(new TypeError('Failed to fetch')) : Promise.resolve(Response.json(user)))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  await settle()
  expect(deleteAccountDialog().querySelector('[role="alert"]')?.textContent).toBe('Could not delete your account. Try again.')
  expect(browser.location.pathname).toBe('/')
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(false)
})

test('an expired session during account deletion signs out', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  await settle()
  expect(onSignedOut).toHaveBeenCalledTimes(1)
  expect(browser.location.pathname).toBe('/')
})

test('an org owner sees the orgs to hand over instead of the confirm field', async () => {
  await openDeleteAccount([...organizations, { id: 'org-4', name: 'a-owner', role: 'owner' as const, memberCount: 2 }])
  expect(deleteAccountDialog().querySelector('p')?.textContent).toBe('Transfer ownership or delete these 2 organizations first:')
  expect(document.getElementById(deleteAccountDialog().getAttribute('aria-describedby') ?? '')).toBe(deleteAccountDialog().querySelector('p'))
  expect([...deleteAccountDialog().querySelectorAll('li a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
    ['z-ownerOwner', '/orgs/org-3/settings'],
    ['a-ownerOwner', '/orgs/org-4/settings'],
  ])
  expect(deleteAccountDialog().querySelector('input')).toBeNull()
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(true)
})

test('an owner of many orgs sees every org in the list', async () => {
  const owned = Array.from({ length: 8 }, (_, index) => ({ id: `owned-${index + 1}`, name: `owned-${index + 1}`, role: 'owner' as const, memberCount: 2 }))
  await openDeleteAccount(owned)
  expect(deleteAccountDialog().querySelector('p')?.textContent).toBe('Transfer ownership or delete these 8 organizations first:')
  expect([...deleteAccountDialog().querySelectorAll('li a')].map((link) => link.getAttribute('href'))).toEqual(owned.map((organization) => `/orgs/${organization.id}/settings`))
  expect(button('Cancel', deleteAccountDialog()).disabled).toBe(false)
})

test('an owner of one org sees the singular message', async () => {
  await openDeleteAccount(organizations)
  expect(deleteAccountDialog().querySelector('p')?.textContent).toBe('Transfer ownership or delete this organization first:')
  expect(deleteAccountDialog().querySelectorAll('li')).toHaveLength(1)
})

for (const [status, message] of [
  [409, 'Transfer or delete the organizations you own, then try again.'],
  [500, 'Could not delete your account. Try again.'],
] as const) test(`a ${status} account deletion response shows its message in the dialog`, async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status })))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  expect(deleteAccountDialog().open).toBe(true)
  const alert = deleteAccountDialog().querySelector('[role="alert"]')!
  expect(alert.textContent).toBe(message)
  expect(alert.className).toBe('dialog-error')
  expect(onSignedOut).not.toHaveBeenCalled()
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(false)
})

test('a 409 with owned orgs replaces a stale org list with the blocked view until the dialog closes', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json({ error: { code: 'ORG_OWNER', message: 'Transfer or delete the organizations you own, then try again.', organizations: [{ id: 'org-9', name: 'new-owner' }] } }, { status: 409 })))
  await openDeleteAccount()
  await confirmDeleteAccount('member@example.com')
  await act(async () => button('Delete account', deleteAccountDialog()).click())
  await settle()
  expect(deleteAccountDialog().querySelector('p')?.textContent).toBe('Transfer ownership or delete this organization first:')
  expect([...deleteAccountDialog().querySelectorAll('li a')].map((link) => [link.textContent, link.getAttribute('href')])).toEqual([['new-ownerOwner', '/orgs/org-9/settings']])
  expect(deleteAccountDialog().querySelector('input')).toBeNull()
  expect(deleteAccountDialog().querySelector('[role="alert"]')).toBeNull()
  expect(button('Delete account', deleteAccountDialog()).disabled).toBe(true)
  await act(async () => deleteAccountDialog().dispatchEvent(new browser.Event('close')))
  expect(deleteAccountDialog().querySelector('input')).not.toBeNull()
})

function holdExitAnimation(element: Element) {
  let finish = () => {}
  const finished = new Promise<void>((resolve) => { finish = resolve })
  element.getAnimations = () => [{ finished } as unknown as Animation]
  return finish
}

test('the save bar stays mounted until its exit animation finishes', async () => {
  await renderAccount('/account', <GeneralPage />)
  await edit('New Name')
  const saveBar = container.querySelector('.account-save-bar')!
  expect(saveBar.classList.contains('account-save-bar-leaving')).toBe(false)
  const finishExit = holdExitAnimation(saveBar)
  await act(async () => button('Discard').click())
  expect(saveBar.classList.contains('account-save-bar-leaving')).toBe(true)
  expect(container.querySelector('.account-sections-editing')).not.toBeNull()
  await act(async () => finishExit())
  expect(container.querySelector('.account-save-bar')).toBeNull()
  expect(container.querySelector('.account-sections-editing')).toBeNull()
})

test('editing again interrupts the save bar exit', async () => {
  await renderAccount('/account', <GeneralPage />)
  await edit('New Name')
  const saveBar = container.querySelector('.account-save-bar')!
  const finishExit = holdExitAnimation(saveBar)
  await act(async () => button('Discard').click())
  await edit('Another Name')
  await act(async () => finishExit())
  expect(container.querySelector('.account-save-bar')).toBe(saveBar)
  expect(saveBar.classList.contains('account-save-bar-leaving')).toBe(false)
})

test('the name input opts out of browser autofill', async () => {
  await renderAccount('/account', <GeneralPage />)
  expect(input().getAttribute('autocomplete')).toBe('off')
})

test('shows inline name errors after editing and clears them for valid names', async () => {
  await renderAccount('/account', <GeneralPage />)
  const message = () => container.querySelector('.account-name-error')?.textContent ?? null
  expect(message()).toBeNull()
  expect(input().hasAttribute('aria-invalid')).toBe(false)
  for (const [value, hint, description] of [
    ['   ', 'Required', 'Enter a name.'],
    ['界'.repeat(33), '33/32', 'Name must be 32 characters or fewer.'],
    [`  ${'😀'.repeat(38)}  `, '38/32', 'Name must be 32 characters or fewer.'],
  ]) {
    await edit(value)
    expect(button('Save').disabled).toBe(true)
    expect(message()).toBe(hint)
    expect(input().getAttribute('aria-invalid')).toBe('true')
    expect(document.getElementById(input().getAttribute('aria-describedby')!)?.textContent).toBe(description)
  }
  for (const value of ['界'.repeat(32), '😀'.repeat(32)]) {
    await edit(value)
    expect(button('Save').disabled).toBe(false)
    expect(message()).toBeNull()
    expect(input().hasAttribute('aria-invalid')).toBe(false)
    expect(input().hasAttribute('aria-describedby')).toBe(false)
  }
})

test('submits a trimmed name with Enter and updates the session after saving', async () => {
  let finish!: (response: Response) => void
  request.mockImplementation(() => new Promise<Response>((resolve) => { finish = resolve }))
  await renderAccount('/account', <GeneralPage />)
  await edit('  New Name  ')
  await act(() => input().form!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true })))
  expect(request).toHaveBeenCalledTimes(1)
  expect(request.mock.calls[0]?.[0]).toBe('https://api.keysy.net/v0/me')
  expect(request.mock.calls[0]?.[1]).toMatchObject({ method: 'PATCH', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ displayName: 'New Name' }) })
  expect(request.mock.calls[0]?.[1].signal).toBeInstanceOf(AbortSignal)
  expect(input().disabled).toBe(true)
  expect(button('Discard').disabled).toBe(true)
  const savingButton = container.querySelector<HTMLButtonElement>('button[type="submit"]')!
  expect(savingButton.disabled).toBe(true)
  expect(savingButton.dataset.saveState).toBe('saving')
  expect(savingButton.getAttribute('aria-busy')).toBe('true')
  expect(savingButton.getAttribute('aria-label')).toBe('Saving')
  expect(savingButton.querySelector('.account-save-label')?.textContent).toBe('Save')
  const saveSpinner = savingButton.querySelector('.account-save-spinner')!
  const saveCheck = savingButton.querySelector('.account-save-check')!
  expect(saveSpinner.getAttribute('aria-hidden')).toBe('true')
  expect(saveCheck.getAttribute('aria-hidden')).toBe('true')
  await act(() => input().form!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true })))
  expect(request).toHaveBeenCalledTimes(1)
  const updated = { ...user, displayName: 'New Name' }
  await act(async () => finish(Response.json(updated)))
  expect(onUserChange).toHaveBeenCalledWith(updated)
  await act(() => root.render(<CurrentUserContext.Provider value={{ user: updated, organizations, organization: organizations[0], createOrganization: async () => null, deleteOrganization: async () => null, onUserChange, onSignedOut, onSignOutRequest }}><QueryClientProvider client={new QueryClient()}><AccountLayout><GeneralPage /></AccountLayout></QueryClientProvider></CurrentUserContext.Provider>))
  expect(input().value).toBe('New Name')
  const saveBar = container.querySelector('.account-save-bar')!
  const finishExit = holdExitAnimation(saveBar)
  expect(saveBar.classList.contains('account-save-bar-leaving')).toBe(false)
  expect(savingButton.dataset.saveState).toBe('saved')
  expect(savingButton.getAttribute('aria-busy')).toBe('false')
  expect(savingButton.getAttribute('aria-label')).toBe('Saved')
  expect(savingButton.querySelector('.account-save-spinner')).toBe(saveSpinner)
  expect(savingButton.querySelector('.account-save-check')).toBe(saveCheck)
  expect(savingButton.disabled).toBe(true)
  expect(button('Discard').disabled).toBe(true)
  expect(container.querySelector('.account-save-success')?.textContent).toBe('Saved')
  expect(container.querySelector('.account-save-spinner')?.getAttribute('aria-hidden')).toBe('true')
  expect(container.querySelector('.account-save-check')?.getAttribute('aria-hidden')).toBe('true')
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 850)) })
  expect(saveBar.classList.contains('account-save-bar-leaving')).toBe(true)
  expect(savingButton.dataset.saveState).toBe('saved')
  expect(savingButton.getAttribute('aria-label')).toBe('Saved')
  await act(async () => finishExit())
  expect(container.querySelector('.account-save-bar')).toBeNull()
})

test('editing during the success message cancels dismissal and keeps the new draft', async () => {
  const updated = { ...user, displayName: 'New Name' }
  request.mockImplementation(() => Promise.resolve(Response.json(updated)))
  await renderAccount('/account', <GeneralPage />)
  await edit('New Name')
  await act(async () => button('Save').click())
  await renderAccount('/account', <GeneralPage />, updated)
  expect(button('Save').dataset.saveState).toBe('saved')
  expect(container.querySelector('.account-save-check')).not.toBeNull()
  await edit('Another Name')
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 850)) })
  expect(input().value).toBe('Another Name')
  expect(container.querySelector('.account-save-bar-leaving')).toBeNull()
  expect(container.querySelector('.account-save-check')?.getAttribute('aria-hidden')).toBe('true')
  expect(button('Save').dataset.saveState).toBe('idle')
  expect(button('Save').getAttribute('aria-label')).toBeNull()
  expect(button('Save').disabled).toBe(false)
  expect(container.querySelector('.account-save-bar [role="status"]')?.textContent).toBe('1 unsaved change')
})

test('save failures retain the draft and clear the alert on edit or discard', async () => {
  for (const respond of [
    () => Promise.reject(new TypeError('Network error')),
  ]) {
    request.mockImplementation(respond)
    await renderAccount('/account', <GeneralPage />)
    await edit('Draft')
    await act(async () => button('Save').click())
    expect(input().value).toBe('Draft')
    expect(button('Retry', container.querySelector('.account-save-bar')!).disabled).toBe(false)
    expect(container.querySelector('.account-save-bar [role="alert"]')?.textContent).toBe("Couldn't reach Keysy")
    await edit('Draft changed')
    expect(button('Save').dataset.saveState).toBe('idle')
    expect(button('Save').getAttribute('aria-label')).toBeNull()
    expect(container.querySelector('[role="alert"]')).toBeNull()
    await act(async () => button('Save').click())
    await act(() => button('Discard').click())
    expect(container.querySelector('[role="alert"]')).toBeNull()
    await act(() => root.unmount())
    root = createRoot(container)
  }
})

test('a rejected refresh signs out after saving', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  expect(request.mock.calls.map((call) => call[0])).toEqual(['https://api.keysy.net/v0/me', 'https://auth.keysy.net/v0/auth/refresh'])
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('the agent preference is saved and errors leave the setting unchanged', async () => {
  await renderAccount('/account', <GeneralPage />)
  const toggle = container.querySelector<HTMLButtonElement>('[aria-label="Apply agent changes automatically"]')!
  request.mockImplementation(() => Promise.resolve(Response.json({ ...user, agentAutoApply: true })))
  await act(async () => toggle.click())
  expect(request.mock.calls[0][1].body).toBe(JSON.stringify({ agentAutoApply: true }))
  expect(onUserChange).toHaveBeenCalledWith({ ...user, agentAutoApply: true })
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await act(async () => toggle.click())
  expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not save. Try again.')
  expect(toggle.getAttribute('aria-checked')).toBe('false')
})

for (const agentAutoApply of [false, true]) {
  test(`the agent switch responds before saving from ${agentAutoApply}`, async () => {
    const sessionUser = { ...user, agentAutoApply }
    let finish!: (response: Response) => void
    request.mockImplementation(() => new Promise<Response>((resolve) => { finish = resolve }))
    await renderAccount('/account', <GeneralPage />, sessionUser)
    await edit('Draft Name')
    const toggle = container.querySelector<HTMLButtonElement>('[aria-label="Apply agent changes automatically"]')!
    await act(() => toggle.click())
    expect(toggle.getAttribute('aria-checked')).toBe(String(!agentAutoApply))
    expect(request.mock.calls[0][1].body).toBe(JSON.stringify({ agentAutoApply: !agentAutoApply }))
    expect(onUserChange).not.toHaveBeenCalled()
    expect(toggle.disabled).toBe(true)
    await act(() => toggle.click())
    await act(() => input().form!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true })))
    expect(request).toHaveBeenCalledTimes(1)
    const updated = { ...sessionUser, agentAutoApply: !agentAutoApply }
    await act(async () => finish(Response.json(updated)))
    expect(onUserChange).toHaveBeenCalledWith(updated)
    await renderAccount('/account', <GeneralPage />, updated)
    expect(toggle.getAttribute('aria-checked')).toBe(String(!agentAutoApply))
    expect(toggle.disabled).toBe(false)
    expect(input().value).toBe('Draft Name')
  })

  test(`the agent switch restores ${agentAutoApply} after a failed save and allows retry`, async () => {
    let finish!: (response: Response) => void
    request.mockImplementation(() => new Promise<Response>((resolve) => { finish = resolve }))
    await renderAccount('/account', <GeneralPage />, { ...user, agentAutoApply })
    const toggle = container.querySelector<HTMLButtonElement>('[aria-label="Apply agent changes automatically"]')!
    await act(() => toggle.click())
    expect(toggle.getAttribute('aria-checked')).toBe(String(!agentAutoApply))
    await act(async () => finish(new Response(null, { status: 503 })))
    expect(toggle.getAttribute('aria-checked')).toBe(String(agentAutoApply))
    expect(container.querySelector('[role="alert"]')?.textContent).toBe('Could not save. Try again.')
    expect(onUserChange).not.toHaveBeenCalled()
    expect(toggle.disabled).toBe(false)
    await act(() => toggle.click())
    expect(toggle.getAttribute('aria-checked')).toBe(String(!agentAutoApply))
    expect(container.querySelector('[role="alert"]')).toBeNull()
    expect(request).toHaveBeenCalledTimes(2)
    await act(async () => finish(new Response(null, { status: 503 })))
  })
}

for (const requestId of ['req-123', null]) test(`save server error displays request ID ${requestId}`, async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 500, headers: requestId ? { 'X-Request-ID': requestId } : {} })))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  const errorDialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(errorDialog?.querySelector('h2')?.textContent).toBe("Couldn't save changes")
  expect(errorDialog.textContent).toContain('Your unsaved change is still here. Try again in a moment.')
  expect(document.getElementById(errorDialog.getAttribute('aria-describedby') ?? '')).toBe(errorDialog.querySelector('p'))
  expect(errorDialog.textContent?.includes('Request ID')).toBe(requestId !== null)
  if (requestId) expect(errorDialog.textContent).toContain(requestId)
  expect(container.querySelector('.account-save-bar [role="status"]')?.textContent).toBe('1 unsaved change')
  expect(button('Save').textContent).toBe('Save')
  expect(input().value).toBe('Draft')
})

for (const body of ['not json', '{}']) test(`save success with an invalid body ${body} opens the server dialog`, async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(body, { status: 200, headers: { 'X-Request-ID': 'req-200' } })))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  expect(container.querySelector('dialog[open]')?.textContent).toContain('req-200')
  expect(container.querySelector('.account-save-bar [role="alert"]')).toBeNull()
})

for (const action of ['Retry', 'Close']) test(`save server dialog ${action}`, async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 500 })))
  request.mockImplementationOnce(() => Promise.resolve(Response.json({ ...user, displayName: 'Draft' })))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  const errorDialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  await act(async () => { [...errorDialog.querySelectorAll('button')].find((button) => button.textContent === action)!.click(); await new Promise((resolve) => setTimeout(resolve, 10)) })
  expect(errorDialog.open).toBe(false)
  expect(request).toHaveBeenCalledTimes(action === 'Retry' ? 2 : 1)
  expect(input().value).toBe('Draft')
  if (action === 'Close') expect(document.activeElement).toBe(input())
  if (action === 'Retry') expect(container.querySelector('.account-save-success')?.textContent).toBe('Saved')
})

test('a refresh server error during save opens the server dialog with the refresh request ID', async () => {
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 401 })))
  request.mockImplementationOnce(() => Promise.resolve(new Response(null, { status: 503, headers: { 'X-Request-ID': 'req-refresh' } })))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  expect(container.querySelector('dialog[open]')?.textContent).toContain('req-refresh')
  expect(container.querySelector('.account-save-bar [role="alert"]')).toBeNull()
})

for (const action of ['retry', 'edit']) test(`save network error and ${action}`, async () => {
  request.mockImplementationOnce(() => Promise.reject(new TypeError('Failed to fetch')))
  await renderAccount('/account', <GeneralPage />)
  await edit('Draft')
  await act(async () => button('Save').click())
  expect(container.querySelector('.account-save-bar [role="alert"]')?.textContent).toBe("Couldn't reach Keysy")
  expect(container.querySelector('dialog[open]')).toBeNull()
  const retry = container.querySelector<HTMLButtonElement>('.account-save-bar button[type="submit"]')!
  expect(retry.textContent).toBe('Retry')
  if (action === 'retry') {
    await act(async () => { retry.click(); await new Promise((resolve) => setTimeout(resolve, 10)) })
    expect(request).toHaveBeenCalledTimes(2)
  } else {
    await edit('Changed')
    expect(container.querySelector('.account-save-bar [role="status"]')?.textContent).toBe('1 unsaved change')
    expect(button('Save').textContent).toBe('Save')
  }
})

const shortcutsSwitch = () => container.querySelector<HTMLButtonElement>('[aria-label="Use keyboard shortcuts"]')!

test('the keyboard shortcuts choice stores only the off state and survives a remount', async () => {
  await renderAccount('/account', <GeneralPage />)
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('true')
  await act(async () => shortcutsSwitch().click())
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('false')
  expect(browser.localStorage.getItem('keysy-keyboard-shortcuts')).toBe('off')
  await act(() => root.render(null))
  await renderAccount('/account', <GeneralPage />)
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('false')
  await act(async () => shortcutsSwitch().click())
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('true')
  expect(browser.localStorage.getItem('keysy-keyboard-shortcuts')).toBeNull()
  expect(request).not.toHaveBeenCalled()
})

test('blocked localStorage keeps the keyboard shortcuts switch working', async () => {
  const blocked = () => { throw new Error('blocked') }
  Object.assign(globalThis, { localStorage: { getItem: blocked, setItem: blocked, removeItem: blocked } })
  await renderAccount('/account', <GeneralPage />)
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('true')
  await act(async () => shortcutsSwitch().click())
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('false')
  await act(async () => shortcutsSwitch().click())
  expect(shortcutsSwitch().getAttribute('aria-checked')).toBe('true')
  Object.assign(globalThis, { localStorage: browser.localStorage })
  await act(async () => shortcutsSwitch().click())
  expect(browser.localStorage.getItem('keysy-keyboard-shortcuts')).toBe('off')
})

test('a user with no organization sees no agent row', async () => {
  await renderAccount('/account', <GeneralPage />, user, [])
  expect(text('.account-sections h2')).toEqual(['Profile', 'Preferences', 'Danger zone'])
  expect(text('.account-sections section:nth-of-type(2) dt')).toEqual(['Theme', 'Show secret icons', 'Use keyboard shortcuts'])
})
