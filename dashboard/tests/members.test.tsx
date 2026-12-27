import { QueryClient, QueryClientProvider, QueryObserver } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { CurrentUserContext } = await import('../src/components/current-user')
const { default: MemberList } = await import('../src/components/member-list')
const { parseMembers } = await import('../src/lib/member-queries')
const { serverError, testLoadFailed } = await import('./load-failed-cases')

let browser: Window
let root: Root
let container: HTMLDivElement
const organization = { id: 'org-1', name: 'platform', role: 'developer' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
const apiMembers = [
  { userId: 'user-sam', name: 'Sam Rivera', email: 'sam@acme.dev', role: 'developer', deleting: false },
  { userId: 'user-alex', name: 'Alex Kim', email: 'alex@acme.dev', role: 'owner', deleting: false },
  { userId: 'user-id', name: 'Jordan Lee', email: 'jordan@acme.dev', role: 'developer', deleting: false },
]
const apiInvitations = [
  { id: 'invitation-casey', email: 'casey@acme.dev', role: 'developer', status: 'pending', expiresAt: '2026-12-05T08:30:00Z' },
  { id: 'invitation-morgan', email: 'morgan@acme.dev', role: 'admin', status: 'expired', expiresAt: '2026-11-20T08:30:00Z' },
]
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
const originalAuthURL = process.env.VITE_AUTH_URL
let request: ReturnType<typeof mock>
let onSignedOut: ReturnType<typeof mock>

beforeEach(() => {
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  request = mock((url: string) => url === 'https://api.keysy.net/v0/orgs/org-1/members'
    ? Promise.resolve(Response.json(apiMembers))
    : Promise.reject(new Error(`Unexpected request ${url}`)))
  onSignedOut = mock(() => {})
  globalThis.fetch = ((url: string, init?: RequestInit) => url === 'https://api.keysy.net/v0/orgs/org-1/invitations'
    ? Promise.resolve(Response.json(apiInvitations))
    : request(url, init)) as typeof fetch
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(browser.HTMLElement.prototype, { hidePopover() {} })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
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

async function renderMembers(role: 'owner' | 'admin' | 'developer' = 'developer', client = new QueryClient()) {
  const currentUser = { user, organizations: [{ ...organization, role }], organization: { ...organization, role }, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><MemberList /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

function respondWithMembers(roles: Record<string, string>) {
  request.mockImplementation(() => Promise.resolve(Response.json(apiMembers.map((member) => ({ ...member, role: roles[member.userId] ?? member.role })))))
}

function tableRows() {
  return [...container.querySelectorAll('tbody tr')].map((row) => [...row.querySelectorAll('td')].map((cell) => cell.textContent))
}

test('Members shows the People navigation and one page heading', async () => {
  await renderMembers()
  const nav = container.querySelector('nav[aria-label="People"]')!
  expect([...nav.querySelectorAll('a')].map((link) => [link.textContent, link.getAttribute('href'), link.getAttribute('aria-current')])).toEqual([
    ['Members', '/orgs/org-1/people', 'page'],
    ['Invitations2', '/orgs/org-1/people/invitations', null],
  ])
  expect(nav.querySelector('.account-nav-count')?.textContent).toBe('2')
  expect(nav.querySelector('button')).toBeNull()
  expect([...container.querySelectorAll('h1')].map((heading) => heading.textContent)).toEqual(['Members'])
})

function rowMenus() {
  return Object.fromEntries([...container.querySelectorAll('tbody tr')].flatMap((row) => {
    const more = row.querySelector('button')
    if (!more) return []
    const items = [...row.querySelectorAll('[popover] button')].map((item) => item.textContent)
    return [[more.getAttribute('aria-label'), items]]
  }))
}

function nameHeader() {
  return [...container.querySelectorAll<HTMLTableCellElement>('th')].find((cell) => cell.textContent === 'Name')!
}

async function search(value: string) {
  const field = container.querySelector<HTMLInputElement>('input')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(field, value)
    field.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}

test('Members shows the table skeleton while the list loads', async () => {
  request.mockImplementation(() => new Promise<Response>(() => {}))
  await renderMembers()
  expect(container.querySelector('h1')?.textContent).toBe('Members')
  expect(container.querySelector('.skeleton-table')).not.toBeNull()
  expect(container.querySelector('table')).toBeNull()
  expect(container.querySelector('[role="status"]')?.textContent).toBe('Loading members...')
  expect(container.querySelector('.skeleton-member-table')?.getAttribute('aria-busy')).toBe('true')
})

test('Members lists the org members by name with their roles', async () => {
  await renderMembers()
  expect(request.mock.calls[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/members')
  expect((request.mock.calls[0][1] as RequestInit).credentials).toBe('include')
  expect(container.querySelector('input')?.getAttribute('placeholder')).toBe('Search members')
  expect([...container.querySelectorAll('th')].map((cell) => cell.textContent)).toEqual(['Name', 'Email', 'Role'])
  expect(tableRows()).toEqual([
    ['Alex Kim', 'alex@acme.dev', 'Owner'],
    ['Jordan Lee', 'jordan@acme.dev', 'Developer'],
    ['Sam Rivera', 'sam@acme.dev', 'Developer'],
  ])
  expect(nameHeader().getAttribute('aria-sort')).toBe('ascending')
})

test('Members shows the Deleting badge only for members scheduled for deletion', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(apiMembers.map((member) => ({
    ...member,
    deleting: member.userId === 'user-sam',
  })))))
  await renderMembers()
  const nameCells = [...container.querySelectorAll('tbody tr td:first-child')]
  expect(nameCells.find((cell) => cell.querySelector('.member-deleting'))?.textContent).toBe('Sam RiveraDeleting')
  expect(container.querySelectorAll('.member-deleting')).toHaveLength(1)
  expect(nameCells.filter((cell) => !cell.querySelector('.member-deleting'))).toHaveLength(2)
})

test('an Owner gets a row menu on every member but the Owner', async () => {
  respondWithMembers({ 'user-id': 'owner', 'user-alex': 'admin' })
  await renderMembers('owner')
  expect([...container.querySelectorAll('th')].map((cell) => cell.textContent)).toEqual(['Name', 'Email', 'Role', ''])
  expect(rowMenus()).toEqual({
    'More actions for Alex Kim': ['Change role', 'Transfer ownership', 'Remove'],
    'More actions for Sam Rivera': ['Change role', 'Transfer ownership', 'Remove'],
  })
})

test('an Owner sees only Remove in a deleting member menu', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(apiMembers.map((member) => ({
    ...member,
    role: member.userId === 'user-id' ? 'owner' : member.userId === 'user-alex' ? 'admin' : member.role,
    deleting: member.userId === 'user-sam',
  })))))
  await renderMembers('owner')
  expect(rowMenus()).toEqual({
    'More actions for Alex Kim': ['Change role', 'Transfer ownership', 'Remove'],
    'More actions for Sam Rivera': ['Remove'],
  })
})

test('parseMembers requires a boolean deleting field', () => {
  expect(() => parseMembers([{ userId: 'user-sam', name: 'Sam Rivera', email: 'sam@acme.dev', role: 'developer' }])).toThrow('Invalid member')
  expect(() => parseMembers([{ userId: 'user-sam', name: 'Sam Rivera', email: 'sam@acme.dev', role: 'developer', deleting: 'true' }])).toThrow('Invalid member')
})

test('an Admin gets a row menu on Developers only', async () => {
  respondWithMembers({ 'user-id': 'admin' })
  await renderMembers('admin')
  expect(rowMenus()).toEqual({ 'More actions for Sam Rivera': ['Remove'] })
  expect(document.getElementById('member-menu-user-sam')?.querySelector('hr')).toBeNull()
})

test('a Developer gets no row menu column', async () => {
  await renderMembers('developer')
  expect(container.querySelectorAll('th')).toHaveLength(3)
  expect(rowMenus()).toEqual({})
})

test('the row menus follow the viewer role in the member list and recheck the stale organization role', async () => {
  const client = new QueryClient()
  client.setQueryData(['organizations', 'user-id'], [{ ...organization, role: 'owner' }])
  await renderMembers('owner', client)
  expect(container.querySelectorAll('th')).toHaveLength(3)
  expect(rowMenus()).toEqual({})
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(true)
})

test('Members keeps the organizations when the viewer role is unchanged', async () => {
  const client = new QueryClient()
  client.setQueryData(['organizations', 'user-id'], [organization])
  await renderMembers('developer', client)
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(false)
})

test('the Name header reverses the members', async () => {
  await renderMembers()
  await act(() => nameHeader().querySelector('button')!.click())
  expect(tableRows().map((row) => row[0])).toEqual(['Sam Rivera', 'Jordan Lee', 'Alex Kim'])
  expect(nameHeader().getAttribute('aria-sort')).toBe('descending')
})

test('Members search matches the name or the email', async () => {
  await renderMembers()
  await search('ALEX')
  expect(tableRows().map((row) => row[0])).toEqual(['Alex Kim'])
  await search('sam@')
  expect(tableRows().map((row) => row[0])).toEqual(['Sam Rivera'])
  await search('nobody')
  expect(tableRows()).toEqual([['No members match “nobody”']])
})

test('Members hides cached members and rechecks the organizations when the organization is not found', async () => {
  const client = new QueryClient()
  client.setQueryData(['members', 'user-id', 'org-1'], apiMembers)
  client.setQueryData(['organizations', 'user-id'], [organization])
  request.mockImplementation(() => Promise.resolve(Response.json({ error: { code: 'ORG_NOT_FOUND' } }, { status: 404 })))
  await renderMembers('owner', client)
  expect(container.querySelector('[role="alert"] h2')?.textContent).toBe('Could not load members')
  expect(container.querySelector('table')).toBeNull()
  expect(container.querySelector('.account-toolbar')).toBeNull()
  expect(container.querySelector('nav[aria-label="People"]')).not.toBeNull()
  expect(container.querySelector('h1')?.textContent).toBe('Members')
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(true)
})

test('Members signs out when the session has expired', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderMembers()
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

function membersAPI(remove: () => Promise<Response>, deleting = false) {
  let members = apiMembers.map((member) => ({ ...member, role: member.userId === 'user-id' ? 'owner' : member.userId === 'user-alex' ? 'admin' : member.role, deleting: deleting && member.userId === 'user-alex' }))
  request.mockImplementation((url: string, init: RequestInit = {}) => {
    if (url === 'https://api.keysy.net/v0/orgs/org-1/members' && !init.method) return Promise.resolve(Response.json(members))
    if (url === 'https://api.keysy.net/v0/orgs/org-1/members/user-alex' && init.method === 'DELETE') return remove().then((response) => {
      if (response.status === 204) members = members.filter(({ userId }) => userId !== 'user-alex')
      return response
    })
    if (url === 'https://auth.keysy.net/v0/auth/refresh') return Promise.resolve(new Response(null, { status: 401 }))
    return Promise.reject(new Error(`Unexpected request ${init.method ?? 'GET'} ${url}`))
  })
}
function memberDialog() { return container.querySelector<HTMLDialogElement>('dialog[open]') ?? container.querySelector<HTMLDialogElement>('dialog')! }
function dialogButton(label: string) { return [...memberDialog().querySelectorAll<HTMLButtonElement>('button')].find((item) => item.textContent === label)! }
async function openRemove() {
  const menu = document.getElementById('member-menu-user-alex')!
  await act(() => [...menu.querySelectorAll('button')].find((item) => item.textContent === 'Remove')!.click())
  expect(memberDialog().open).toBe(true)
}
async function settleMembers() { await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) }) }
function memberRequests() { return request.mock.calls.map(([url, init]) => `${(init as RequestInit | undefined)?.method ?? 'GET'} ${url}`) }

function changeRoleAPI(change: () => Promise<Response>) {
  let members = apiMembers.map((member) => ({ ...member, role: member.userId === 'user-id' ? 'owner' : member.userId === 'user-alex' ? 'admin' : member.role }))
  request.mockImplementation((url: string, init: RequestInit = {}) => {
    if (url === 'https://api.keysy.net/v0/orgs/org-1/members' && !init.method) return Promise.resolve(Response.json(members))
    if (url === 'https://api.keysy.net/v0/orgs/org-1/members/user-sam' && init.method === 'PATCH') return change().then((response) => {
      if (response.status === 200) members = members.map((member) => member.userId === 'user-sam' ? { ...member, role: JSON.parse(init.body as string).role } : member)
      return response
    })
    if (url === 'https://auth.keysy.net/v0/auth/refresh') return Promise.resolve(new Response(null, { status: 401 }))
    return Promise.reject(new Error(`Unexpected request ${init.method ?? 'GET'} ${url}`))
  })
}

async function openChangeRole() {
  const menu = document.getElementById('member-menu-user-sam')!
  await act(() => [...menu.querySelectorAll('button')].find((item) => item.textContent === 'Change role')!.click())
  expect(memberDialog().open).toBe(true)
}

test('an Owner opens the change role dialog with the current role', async () => {
  changeRoleAPI(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderMembers('owner')
  await openChangeRole()
  expect(memberDialog().querySelector('h2')?.textContent).toBe("Change Sam Rivera's role")
  expect(memberDialog().querySelector('legend')?.textContent).toBe('Role')
  expect(memberDialog().querySelector('legend')?.className).toBe('visually-hidden')
  expect([...memberDialog().querySelectorAll<HTMLInputElement>('input[type="radio"]')].map((input) => [input.value, input.checked])).toEqual([['admin', false], ['developer', true]])
  expect([...memberDialog().querySelectorAll('button')].map((button) => button.textContent)).toEqual(['Cancel', 'Change role'])
})

test('changing a member role sends PATCH, updates the row, and refetches', async () => {
  changeRoleAPI(() => Promise.resolve(Response.json({ ...apiMembers[0], role: 'admin' })))
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  await settleMembers()
  const patch = request.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'PATCH')!
  expect(patch[0]).toBe('https://api.keysy.net/v0/orgs/org-1/members/user-sam')
  expect((patch[1] as RequestInit).headers).toEqual({ 'Content-Type': 'application/json' })
  expect((patch[1] as RequestInit).body).toBe('{"role":"admin"}')
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(tableRows().find((row) => row[0] === 'Sam Rivera')?.[2]).toBe('Admin')
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members', 'PATCH https://api.keysy.net/v0/orgs/org-1/members/user-sam', 'GET https://api.keysy.net/v0/orgs/org-1/members'])
})

test('submitting an unchanged role closes the dialog without a request', async () => {
  changeRoleAPI(() => Promise.resolve(Response.json(apiMembers[0])))
  await renderMembers('owner')
  await openChangeRole()
  await act(async () => dialogButton('Change role').click())
  await settleMembers()
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members'])
})

test('a role change disables the dialog while pending and updates the cached member before refetch', async () => {
  let finish!: (response: Response) => void
  let finishList!: (response: Response) => void
  let listRequests = 0
  const members = apiMembers.map((member) => ({ ...member, role: member.userId === 'user-id' ? 'owner' : member.userId === 'user-alex' ? 'admin' : member.role }))
  request.mockImplementation((url: string, init: RequestInit = {}) => {
    if (url.endsWith('/members') && !init.method) {
      if (++listRequests === 1) return Promise.resolve(Response.json(members))
      return new Promise<Response>((resolve) => { finishList = resolve })
    }
    if (init.method === 'PATCH') return new Promise<Response>((resolve) => { finish = resolve })
    return Promise.reject(new Error(`Unexpected request ${url}`))
  })
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  expect([...memberDialog().querySelectorAll('button')].map((button) => [button.textContent, button.disabled])).toEqual([['Cancel', true], ['Change role', true]])
  expect([...memberDialog().querySelectorAll<HTMLInputElement>('input')].every((input) => input.disabled)).toBe(true)
  await act(async () => finish(Response.json({ ...apiMembers[0], role: 'admin' })))
  await settleMembers()
  expect(tableRows().find((row) => row[0] === 'Sam Rivera')?.[2]).toBe('Admin')
  expect(listRequests).toBe(2)
  await act(async () => finishList(Response.json(members.map((member) => member.userId === 'user-sam' ? { ...member, role: 'admin' } : member))))
})

for (const status of [403, 404]) test(`a ${status} role change closes the dialog and refetches members and organizations`, async () => {
  changeRoleAPI(() => Promise.resolve(new Response(null, { status })))
  const client = new QueryClient()
  const fetchOrganizations = mock(() => Promise.resolve([{ ...organization, role: 'owner' }]))
  const observer = new QueryObserver(client, { queryKey: ['organizations', 'user-id'], queryFn: fetchOrganizations })
  const unsubscribe = observer.subscribe(() => {})
  await settleMembers()
  await renderMembers('owner', client)
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  await settleMembers()
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(memberRequests().filter((item) => item.startsWith('GET '))).toHaveLength(2)
  expect(fetchOrganizations).toHaveBeenCalledTimes(2)
  unsubscribe()
})

test('a 409 role change keeps the dialog open, explains the deletion, and refetches members', async () => {
  changeRoleAPI(() => Promise.resolve(new Response(null, { status: 409 })))
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  await settleMembers()
  expect(memberDialog().open).toBe(true)
  expect(memberDialog().querySelector('.dialog-error')?.textContent).toBe("Sam Rivera's account is being deleted. You can only remove them.")
  expect(memberRequests().filter((item) => item.startsWith('GET '))).toHaveLength(2)
})

for (const [label, change] of [
  ['500', () => Promise.resolve(new Response(null, { status: 500 }))],
  ['network error', () => Promise.reject(new Error('Network error'))],
] as const) test(`a ${label} role change keeps the dialog open with an error`, async () => {
  changeRoleAPI(change)
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  expect(memberDialog().open).toBe(true)
  expect(memberDialog().querySelector('.dialog-error')?.textContent).toBe('Could not change the role. Try again.')
})

test('an expired session during a role change signs out', async () => {
  changeRoleAPI(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Change role').click())
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('reopening change role resets an unsubmitted choice', async () => {
  changeRoleAPI(() => Promise.resolve(new Response(null, { status: 500 })))
  await renderMembers('owner')
  await openChangeRole()
  await act(() => memberDialog().querySelector<HTMLInputElement>('input[value="admin"]')!.click())
  await act(async () => dialogButton('Cancel').click())
  await openChangeRole()
  expect(memberDialog().querySelector<HTMLInputElement>('input[value="developer"]')?.checked).toBe(true)
})

test('removing a member confirms, deletes, and refetches the list', async () => {
  let finish!: (response: Response) => void
  membersAPI(() => new Promise<Response>((resolve) => { finish = resolve }))
  const client = new QueryClient()
  client.setQueryData(['organizations', 'user-id'], [{ ...organization, role: 'owner' }])
  await renderMembers('owner', client)
  const dialog = memberDialog()
  const showModal = dialog.showModal.bind(dialog)
  let openedWith: (string | null | undefined)[] = []
  dialog.showModal = () => {
    openedWith = [dialog.querySelector('h2')?.textContent, document.getElementById(dialog.getAttribute('aria-describedby') ?? '')?.textContent]
    showModal()
  }
  await openRemove()
  expect(openedWith).toEqual(['Remove Alex Kim?', 'Alex Kim will lose access to platform and its secrets. You can invite Alex Kim again.'])
  expect(memberDialog().querySelector('h2')?.textContent).toBe('Remove Alex Kim?')
  expect(memberDialog().querySelector('p')?.textContent).toBe('Alex Kim will lose access to platform and its secrets. You can invite Alex Kim again.')
  expect(document.getElementById(memberDialog().getAttribute('aria-describedby') ?? '')).toBe(memberDialog().querySelector('p'))
  expect(dialogButton('Remove').classList.contains('button-danger')).toBe(true)
  await act(async () => dialogButton('Remove').click())
  expect([...memberDialog().querySelectorAll('button')].map((item) => [item.textContent, item.disabled])).toEqual([['Cancel', true], ['Removing...', true]])
  await act(async () => finish(new Response(null, { status: 204 })))
  await settleMembers()
  expect(memberDialog().open).toBe(false)
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members', 'DELETE https://api.keysy.net/v0/orgs/org-1/members/user-alex', 'GET https://api.keysy.net/v0/orgs/org-1/members'])
  expect(tableRows().map((row) => row[0])).not.toContain('Alex Kim')
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(true)
})

test('a deleting member can be removed', async () => {
  membersAPI(() => Promise.resolve(new Response(null, { status: 204 })), true)
  await renderMembers('owner')
  expect(document.getElementById('member-menu-user-alex')?.textContent).toBe('Remove')
  await openRemove()
  await act(async () => dialogButton('Remove').click())
  await settleMembers()
  expect(memberDialog().open).toBe(false)
  expect(tableRows().map((row) => row[0])).not.toContain('Alex KimDeleting')
})

for (const [status, code] of [[404, 'MEMBER_NOT_FOUND'], [403, 'MEMBER_REMOVE_FORBIDDEN']] as const) test(`a ${status} removal closes the dialog and refetches members`, async () => {
  membersAPI(() => Promise.resolve(Response.json({ error: { code } }, { status })))
  await renderMembers('owner')
  await openRemove()
  await act(async () => dialogButton('Remove').click())
  await settleMembers()
  expect(memberDialog().open).toBe(false)
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members', 'DELETE https://api.keysy.net/v0/orgs/org-1/members/user-alex', 'GET https://api.keysy.net/v0/orgs/org-1/members'])
})

for (const [label, remove] of [
  ['500', () => Promise.resolve(Response.json({ error: { message: 'Private API detail' } }, { status: 500 }))],
  ['network error', () => Promise.reject(new Error('Network error'))],
] as const) test(`a ${label} removal shows a fixed error and clears it on close`, async () => {
  membersAPI(remove)
  await renderMembers('owner')
  await openRemove()
  await act(async () => dialogButton('Remove').click())
  expect(memberDialog().open).toBe(true)
  const alert = memberDialog().querySelector('[role="alert"]')!
  expect(alert.textContent).toBe('Could not remove Alex Kim. Try again.')
  expect(alert.className).toBe('dialog-error')
  expect([...memberDialog().querySelectorAll('button')].map((item) => item.disabled)).toEqual([false, false])
  expect(tableRows().map((row) => row[0])).toContain('Alex Kim')
  await act(async () => dialogButton('Cancel').click())
  await openRemove()
  expect(memberDialog().querySelector('[role="alert"]')).toBeNull()
})

test('an expired session during removal signs out', async () => {
  membersAPI(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderMembers('owner')
  await openRemove()
  await act(async () => dialogButton('Remove').click())
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

function transferAPI(transfer: () => Promise<Response>) {
  let members = apiMembers.map((member) => ({ ...member, role: member.userId === 'user-id' ? 'owner' : member.userId === 'user-alex' ? 'admin' : member.role }))
  request.mockImplementation((url: string, init: RequestInit = {}) => {
    if (url === 'https://api.keysy.net/v0/orgs/org-1/members' && !init.method) return Promise.resolve(Response.json(members))
    if (url === 'https://api.keysy.net/v0/orgs/org-1/transfer-ownership' && init.method === 'POST') return transfer().then((response) => {
      if (response.status === 204) members = members.map((member) => ({ ...member, role: member.userId === 'user-id' ? 'admin' : member.userId === JSON.parse(init.body as string).userId ? 'owner' : member.role }))
      return response
    })
    if (url === 'https://auth.keysy.net/v0/auth/refresh') return Promise.resolve(new Response(null, { status: 401 }))
    return Promise.reject(new Error(`Unexpected request ${init.method ?? 'GET'} ${url}`))
  })
}
function transferDialog() { return [...container.querySelectorAll<HTMLDialogElement>('dialog')].find((dialog) => dialog.querySelector('h2')?.textContent?.startsWith('Transfer ownership'))! }
function transferButton(label: string) { return [...transferDialog().querySelectorAll<HTMLButtonElement>('button')].find((item) => item.textContent === label)! }
async function openTransfer() {
  const menu = document.getElementById('member-menu-user-alex')!
  await act(() => [...menu.querySelectorAll('button')].find((item) => item.textContent === 'Transfer ownership')!.click())
  expect(transferDialog().open).toBe(true)
}

test('transferring ownership confirms, posts the member, and refetches with the viewer as an Admin', async () => {
  let finish!: (response: Response) => void
  transferAPI(() => new Promise<Response>((resolve) => { finish = resolve }))
  const client = new QueryClient()
  client.setQueryData(['organizations', 'user-id'], [{ ...organization, role: 'owner' }])
  await renderMembers('owner', client)
  await openTransfer()
  expect(transferDialog().querySelector('h2')?.textContent).toBe('Transfer ownership to Alex Kim?')
  expect(document.getElementById(transferDialog().getAttribute('aria-describedby') ?? '')?.textContent).toBe('Alex Kim can rename and delete platform. You stay in platform as an Admin.')
  expect(transferButton('Transfer ownership').classList.contains('button-danger')).toBe(true)
  await act(async () => transferButton('Transfer ownership').click())
  expect([...transferDialog().querySelectorAll('button')].map((item) => [item.textContent, item.disabled])).toEqual([['Cancel', true], ['Transferring...', true]])
  await act(async () => finish(new Response(null, { status: 204 })))
  await settleMembers()
  expect(transferDialog().open).toBe(false)
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members', 'POST https://api.keysy.net/v0/orgs/org-1/transfer-ownership', 'GET https://api.keysy.net/v0/orgs/org-1/members'])
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({ userId: 'user-alex' })
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(true)
  expect(rowMenus()).toEqual({ 'More actions for Sam Rivera': ['Remove'] })
})

test('a 409 transfer keeps the dialog open, explains the deletion, and refetches members', async () => {
  transferAPI(() => Promise.resolve(new Response(null, { status: 409 })))
  await renderMembers('owner')
  await openTransfer()
  await act(async () => transferButton('Transfer ownership').click())
  await settleMembers()
  expect(transferDialog().open).toBe(true)
  expect(transferDialog().querySelector('.dialog-error')?.textContent).toBe("Alex Kim's account is being deleted. You can only remove them.")
  expect(memberRequests().filter((item) => item.startsWith('GET '))).toHaveLength(2)
  expect([...transferDialog().querySelectorAll('button')].map((item) => [item.textContent, item.disabled])).toEqual([['Cancel', false], ['Transfer ownership', true]])
  await act(async () => transferButton('Transfer ownership').click())
  expect(memberRequests().filter((item) => item.startsWith('POST '))).toHaveLength(1)
  await act(async () => transferButton('Cancel').click())
  await openTransfer()
  expect(transferDialog().querySelector('[role="alert"]')).toBeNull()
  expect(transferButton('Transfer ownership').disabled).toBe(false)
})

test('a transfer shows the viewer as an Admin even when the organization refetch fails', async () => {
  transferAPI(() => Promise.resolve(new Response(null, { status: 204 })))
  const client = new QueryClient()
  const fetchOrganizations = mock(() => fetchOrganizations.mock.calls.length > 1 ? Promise.reject(new Error('Organizations check failed')) : Promise.resolve([{ ...organization, role: 'owner' }]))
  const observer = new QueryObserver(client, { queryKey: ['organizations', 'user-id'], queryFn: fetchOrganizations, retry: false })
  const unsubscribe = observer.subscribe(() => {})
  await settleMembers()
  await renderMembers('owner', client)
  await openTransfer()
  await act(async () => transferButton('Transfer ownership').click())
  await settleMembers()
  expect(fetchOrganizations).toHaveBeenCalledTimes(2)
  expect(client.getQueryState(['organizations', 'user-id'])?.status).toBe('error')
  expect(client.getQueryData<{ role: string }[]>(['organizations', 'user-id'])?.[0].role).toBe('admin')
  unsubscribe()
})

for (const [status, code] of [[404, 'MEMBER_NOT_FOUND'], [403, 'OWNER_TRANSFER_FORBIDDEN']] as const) test(`a ${status} transfer closes the dialog and refetches members`, async () => {
  transferAPI(() => Promise.resolve(Response.json({ error: { code } }, { status })))
  await renderMembers('owner')
  await openTransfer()
  await act(async () => transferButton('Transfer ownership').click())
  await settleMembers()
  expect(transferDialog().open).toBe(false)
  expect(memberRequests()).toEqual(['GET https://api.keysy.net/v0/orgs/org-1/members', 'POST https://api.keysy.net/v0/orgs/org-1/transfer-ownership', 'GET https://api.keysy.net/v0/orgs/org-1/members'])
})

for (const [label, transfer] of [
  ['500', () => Promise.resolve(Response.json({ error: { message: 'Private API detail' } }, { status: 500 }))],
  ['network error', () => Promise.reject(new Error('Network error'))],
] as const) test(`a ${label} transfer shows a fixed error and clears it on close`, async () => {
  transferAPI(transfer)
  await renderMembers('owner')
  await openTransfer()
  await act(async () => transferButton('Transfer ownership').click())
  expect(transferDialog().open).toBe(true)
  expect(transferDialog().querySelector('[role="alert"]')?.textContent).toBe('Could not transfer ownership. Try again.')
  expect([...transferDialog().querySelectorAll('button')].map((item) => item.disabled)).toEqual([false, false])
  await act(async () => transferButton('Cancel').click())
  await openTransfer()
  expect(transferDialog().querySelector('[role="alert"]')).toBeNull()
})

test('an expired session during a transfer signs out', async () => {
  transferAPI(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderMembers('owner')
  await openTransfer()
  await act(async () => transferButton('Transfer ownership').click())
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

for (const role of ['owner', 'admin', 'developer'] as const) test(`Members invite button follows ${role} role`, async () => {
  respondWithMembers({ 'user-id': role })
  await renderMembers(role)
  expect([...container.querySelectorAll('button')].some((button) => button.textContent === 'Invite member')).toBe(role !== 'developer')
})

test('a sent invitation opens the Invitations page', async () => {
  const { setRouterMock } = await import('./setup')
  const navigate = mock((_options: { to: string; replace?: boolean }) => {})
  setRouterMock(() => '/orgs/org-1/people', navigate)
  const listInvitations = globalThis.fetch
  globalThis.fetch = ((url: string, init?: RequestInit) => init?.method === 'POST'
    ? Promise.resolve(new Response(null, { status: 201 }))
    : listInvitations(url, init)) as typeof fetch
  respondWithMembers({ 'user-id': 'owner' })
  await renderMembers('owner')
  await act(() => [...container.querySelectorAll('button')].find((button) => button.textContent === 'Invite member')!.click())
  const dialog = [...container.querySelectorAll('dialog')].find((item) => item.querySelector('input[inputmode="email"]'))!
  const input = dialog.querySelector<HTMLInputElement>('input[inputmode="email"]')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(input, 'casey@acme.dev')
    input.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
  await act(async () => {
    dialog.querySelector('form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(navigate).toHaveBeenCalledWith({ to: '/orgs/org-1/people/invitations' })
})

test('an invitation sent after leaving the page does not navigate back', async () => {
  const { setRouterMock } = await import('./setup')
  const navigate = mock((_options: { to: string; replace?: boolean }) => {})
  setRouterMock(() => '/orgs/org-1/people', navigate)
  let respond = (_response: Response) => {}
  const listInvitations = globalThis.fetch
  globalThis.fetch = ((url: string, init?: RequestInit) => init?.method === 'POST'
    ? new Promise<Response>((resolve) => { respond = resolve })
    : listInvitations(url, init)) as typeof fetch
  respondWithMembers({ 'user-id': 'owner' })
  await renderMembers('owner')
  await act(() => [...container.querySelectorAll('button')].find((button) => button.textContent === 'Invite member')!.click())
  const dialog = [...container.querySelectorAll('dialog')].find((item) => item.querySelector('input[inputmode="email"]'))!
  const input = dialog.querySelector<HTMLInputElement>('input[inputmode="email"]')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(input, 'casey@acme.dev')
    input.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
  await act(async () => {
    dialog.querySelector('form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  await act(() => root.render(null))
  await act(async () => {
    respond(new Response(null, { status: 201 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(navigate).not.toHaveBeenCalled()
})

testLoadFailed('Members', {
  heading: 'Could not load members',
  container: () => container,
  load: async (respond) => { request.mockImplementation(respond); await renderMembers() },
  recover: () => respondWithMembers({}),
  expectContent: () => expect(tableRows()).toHaveLength(3),
})

test('an invalid member list is a server failure', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json([{}], { headers: { 'X-Request-ID': 'req-invalid' } })))
  await renderMembers()
  expect(container.querySelector('[role="alert"] h2')?.textContent).toBe('Could not load members')
  expect(container.querySelector('[role="alert"] code')?.textContent).toBe('req-invalid')
})

for (const [name, refresh, heading, requestID] of [
  ['an error response', serverError({ 'X-Request-ID': 'req-refresh' }), 'Could not load members', 'req-refresh'],
  ['no response', () => Promise.reject(new TypeError('Failed to fetch')), "Couldn't reach Keysy", undefined],
] as const) test(`a session refresh with ${name} fails the member load`, async () => {
  request.mockImplementation((url: string) => url.endsWith('/v0/auth/refresh') ? refresh() : Promise.resolve(new Response(null, { status: 401 })))
  await renderMembers()
  expect(container.querySelector('[role="alert"] h2')?.textContent).toBe(heading)
  expect(container.querySelector('[role="alert"] code')?.textContent).toBe(requestID)
})

test('a failed refetch keeps the invite dialog open', async () => {
  const client = new QueryClient()
  respondWithMembers({ 'user-id': 'owner' })
  await renderMembers('owner', client)
  await act(async () => { [...container.querySelectorAll('button')].find((button) => button.textContent === 'Invite member')!.click() })
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  request.mockImplementation(serverError())
  await act(async () => { await client.refetchQueries({ queryKey: ['members'] }); await new Promise((resolve) => setTimeout(resolve, 10)) })
  expect(container.querySelector('.load-failed')).not.toBeNull()
  expect(dialog.isConnected && dialog.open).toBe(true)
})

test('Try again is disabled while the list is fetching', async () => {
  const client = new QueryClient()
  client.setQueryData(['members', 'user-id', 'org-1'], apiMembers)
  request.mockImplementation(serverError())
  await renderMembers('owner', client)
  await act(async () => { await client.refetchQueries({ queryKey: ['members'] }); await new Promise((resolve) => setTimeout(resolve, 10)) })
  const tryAgain = () => [...container.querySelectorAll('button')].find((button) => button.textContent === 'Try again')!
  expect(tryAgain().disabled).toBe(false)
  request.mockImplementation(() => new Promise<Response>(() => {}))
  await act(async () => { tryAgain().click(); await new Promise((resolve) => setTimeout(resolve, 10)) })
  expect(tryAgain().disabled).toBe(true)
})
