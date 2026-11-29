import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, setSystemTime, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'

const { CurrentUserContext } = await import('../src/components/current-user')
const { default: InvitationList } = await import('../src/components/invitation-list')
const { expiryLabel } = await import('../src/lib/invitation-expiry')

let browser: Window
let root: Root
let container: HTMLDivElement
const organization = { id: 'org-1', name: 'platform', role: 'developer' as const, memberCount: 3 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan Lee', agentAutoApply: false, memberships: [] }
function hoursFromNow(hours: number) {
  return new Date(Date.now() + hours * 3_600_000).toISOString()
}
const apiInvitations = [
  { id: 'invitation-taylor', email: 'taylor@acme.dev', role: 'admin', status: 'pending', expiresAt: hoursFromNow(6 * 24 + 1) },
  { id: 'invitation-morgan', email: 'morgan@acme.dev', role: 'developer', status: 'expired', expiresAt: hoursFromNow(-24) },
  { id: 'invitation-casey', email: 'casey@acme.dev', role: 'developer', status: 'pending', expiresAt: hoursFromNow(3) },
]
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
const originalAuthURL = process.env.VITE_AUTH_URL
let request: ReturnType<typeof mock>
let onSignedOut: ReturnType<typeof mock>

beforeEach(() => {
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  request = mock((url: string) => url === 'https://api.keysy.net/v0/orgs/org-1/invitations'
    ? Promise.resolve(Response.json(apiInvitations))
    : Promise.reject(new Error(`Unexpected request ${url}`)))
  onSignedOut = mock(() => {})
  globalThis.fetch = request
  browser = new Window({ url: 'https://dashboard.keysy.net' })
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

async function renderInvitations(role: 'owner' | 'admin' | 'developer' = 'developer', client = new QueryClient()) {
  const currentUser = { user, organizations: [{ ...organization, role }], organization: { ...organization, role }, onSignedOut } as never
  await act(async () => root.render(
    <CurrentUserContext.Provider value={currentUser}>
      <QueryClientProvider client={client}><InvitationList /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
}

function tableRows() {
  return [...container.querySelectorAll('tbody tr')].map((row) => [...row.querySelectorAll('td')].map((cell) => cell.textContent))
}

function emailHeader() {
  return [...container.querySelectorAll<HTMLTableCellElement>('th')].find((cell) => cell.textContent === 'Email')!
}

async function search(value: string) {
  const field = container.querySelector<HTMLInputElement>('input')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(field, value)
    field.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}

test('Invitations is the current People page and shows the invitation count with one request', async () => {
  await renderInvitations()
  const nav = container.querySelector('nav[aria-label="People"]')!
  expect([...nav.querySelectorAll('a')].map((link) => [link.textContent, link.getAttribute('href'), link.getAttribute('aria-current')])).toEqual([
    ['Members', '/orgs/org-1/people', null],
    ['Invitations3', '/orgs/org-1/people/invitations', 'page'],
  ])
  expect(nav.querySelector('.account-nav-count')?.textContent).toBe('3')
  expect([...container.querySelectorAll('h1')].map((heading) => heading.textContent)).toEqual(['Invitations'])
  expect(request).toHaveBeenCalledTimes(1)
})

test('Invitations shows the table skeleton while the list loads', async () => {
  request.mockImplementation(() => new Promise<Response>(() => {}))
  await renderInvitations()
  expect(container.querySelector('table')).toBeNull()
  expect(container.querySelector('[role="status"]')?.textContent).toBe('Loading invitations...')
  expect(container.querySelector('.skeleton-member-table')?.getAttribute('aria-busy')).toBe('true')
  expect(container.querySelector('.account-nav-count')).toBeNull()
})

test('Invitations lists pending and expired invitations by email', async () => {
  await renderInvitations()
  expect(request.mock.calls[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations')
  expect((request.mock.calls[0][1] as RequestInit).credentials).toBe('include')
  expect(container.querySelector('input')?.getAttribute('placeholder')).toBe('Search invitations')
  expect([...container.querySelectorAll('th')].map((cell) => cell.textContent)).toEqual(['Email', 'Status', 'Role'])
  expect(tableRows()).toEqual([
    ['casey@acme.dev', 'Pending', 'Developer'],
    ['morgan@acme.dev', 'Expired', 'Developer'],
    ['taylor@acme.dev', 'Pending', 'Admin'],
  ])
  expect([...container.querySelectorAll('.invitation-status')].map((badge) => badge.className)).toEqual([
    'invitation-status invitation-status-pending',
    'invitation-status invitation-status-expired',
    'invitation-status invitation-status-pending',
  ])
  expect(emailHeader().getAttribute('aria-sort')).toBe('ascending')
})

// Figma People · Invitations › Invitations · Expiry tooltip: hovering or focusing a Pending badge shows the days left; Expired badges have no tooltip.
test('Pending badges show when the invitation expires', async () => {
  await renderInvitations()
  const badges = [...container.querySelectorAll<HTMLElement>('.invitation-status')]
  expect(badges.map((badge) => badge.dataset.tooltip ?? null)).toEqual(['Expires today', null, 'Expires in 6 days'])
  expect(badges.map((badge) => badge.getAttribute('tabindex'))).toEqual(['0', null, '0'])
})

test('the expiry tooltip counts from when it opens, not from when the list loaded', async () => {
  await renderInvitations()
  const badge = [...container.querySelectorAll<HTMLElement>('.invitation-status-pending')].at(-1)!
  expect(badge.dataset.tooltip).toBe('Expires in 6 days')
  setSystemTime(new Date(Date.now() + 26 * 3_600_000))
  try {
    await act(() => { badge.dispatchEvent(new browser.PointerEvent('pointerover', { bubbles: true }) as unknown as Event) })
    expect(badge.dataset.tooltip).toBe('Expires in 4 days')
    setSystemTime(new Date(Date.now() + 24 * 3_600_000))
    await act(() => { badge.dispatchEvent(new browser.FocusEvent('focusin', { bubbles: true }) as unknown as Event) })
    expect(badge.dataset.tooltip).toBe('Expires in 3 days')
  } finally {
    setSystemTime()
  }
})

test('Escape hides the expiry tooltip until the pointer comes back', async () => {
  await renderInvitations()
  const badge = container.querySelector<HTMLElement>('.invitation-status-pending')!
  await act(() => { document.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Escape' }) as unknown as Event) })
  expect(badge.dataset.tooltipDismissed).toBe('')
  await act(() => { badge.dispatchEvent(new browser.PointerEvent('pointerover', { bubbles: true }) as unknown as Event) })
  expect(badge.dataset.tooltipDismissed).toBeUndefined()
})

test('expiry labels count whole days left', () => {
  const now = Date.parse('2026-11-28T12:00:00Z')
  const at = (hours: number) => new Date(now + hours * 3_600_000).toISOString()
  expect(expiryLabel(at(-1), now)).toBe('Expires today')
  expect(expiryLabel(at(23), now)).toBe('Expires today')
  expect(expiryLabel(at(24), now)).toBe('Expires in 1 day')
  expect(expiryLabel(at(47), now)).toBe('Expires in 1 day')
  expect(expiryLabel(at(7 * 24), now)).toBe('Expires in 7 days')
})

test('Invitations rejects an invitation without a valid expiry time', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json([{ ...apiInvitations[0], expiresAt: 'soon' }])))
  await renderInvitations()
  expect(tableRows()).toEqual([['Could not load invitations. Refresh the page to try again.']])
})

test('the Email header reverses the invitations', async () => {
  await renderInvitations()
  await act(() => emailHeader().querySelector('button')!.click())
  expect(tableRows().map((row) => row[0])).toEqual(['taylor@acme.dev', 'morgan@acme.dev', 'casey@acme.dev'])
  expect(emailHeader().getAttribute('aria-sort')).toBe('descending')
})

for (const role of ['owner', 'admin'] as const) {
  test(`the ${role} gets the permitted invitation menus`, async () => {
    await renderInvitations(role)
    expect([...container.querySelectorAll('th')].map((cell) => cell.textContent)).toEqual(['Email', 'Status', 'Role', ''])
    const menus = [...container.querySelectorAll('tbody tr')].map((row) => [
      row.querySelector('button')?.getAttribute('aria-label'),
      [...row.querySelectorAll('[popover] button')].map((item) => item.textContent),
    ])
    // Pending: Change role (Owner) / Resend / Cancel. Expired: Resend / Delete.
    expect(menus).toEqual(['casey', 'morgan', 'taylor'].map((name) => role === 'admin' && name === 'taylor'
      ? [undefined, []]
      : [`More actions for ${name}@acme.dev`, name === 'morgan'
        ? ['Resend invitation', 'Delete invitation']
        : [...(role === 'owner' ? ['Change role'] : []), 'Resend invitation', 'Cancel invitation']]))
  })
}

test('a Developer gets no row menu column', async () => {
  await renderInvitations('developer')
  expect(container.querySelectorAll('th')).toHaveLength(3)
  expect(container.querySelector('tbody button')).toBeNull()
})

test('Invitations search matches the email', async () => {
  await renderInvitations()
  await search('MORGAN')
  expect(tableRows().map((row) => row[0])).toEqual(['morgan@acme.dev'])
  await search('nobody')
  expect(tableRows()).toEqual([['No invitations match “nobody”']])
})

test('Invitations shows an empty row and no count when the org has no invitations', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json([])))
  await renderInvitations()
  expect(tableRows()).toEqual([['No invitations']])
  expect(container.querySelector('.account-nav-count')).toBeNull()
})

test('Invitations hides cached invitations and rechecks the organizations when the organization is not found', async () => {
  const client = new QueryClient()
  client.setQueryData(['invitations', 'user-id', 'org-1'], apiInvitations)
  client.setQueryData(['organizations', 'user-id'], [organization])
  request.mockImplementation(() => Promise.resolve(Response.json({ error: { code: 'ORG_NOT_FOUND' } }, { status: 404 })))
  await renderInvitations('owner', client)
  expect(tableRows()).toEqual([['Could not load invitations. Refresh the page to try again.']])
  expect(container.querySelector('.account-nav-count')).toBeNull()
  expect(client.getQueryState(['organizations', 'user-id'])?.isInvalidated).toBe(true)
  expect(onSignedOut).not.toHaveBeenCalled()
})

test('Invitations signs out when the session has expired', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderInvitations()
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

for (const role of ['owner', 'admin', 'developer'] as const)
  test(`Invitations invite button follows ${role} role`, async () => {
    await renderInvitations(role)
    expect([...container.querySelectorAll('button')].some((button) => button.textContent === 'Invite member')).toBe(
      role !== 'developer',
    )
  })

async function openInvite(role: 'owner' | 'admin' = 'owner') {
  await renderInvitations(role)
  await act(() =>
    [...container.querySelectorAll('button')].find((button) => button.textContent === 'Invite member')!.click(),
  )
  return container.querySelector<HTMLDialogElement>('dialog')!
}
async function enterInviteEmail(dialog: HTMLDialogElement, value: string) {
  const input = dialog.querySelector<HTMLInputElement>('input[inputmode="email"]')!
  await act(() => {
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}
// Safari ignores autocomplete="off" and offers the user's own addresses on type="email" fields.
// WebKit turns off autocorrect and autocapitalize only for type="email", so a text field sets them itself.
test('the invite email field is a text input without autocomplete, autocorrect, or autocapitalize', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json(apiInvitations)))
  const dialog = await openInvite()
  const input = dialog.querySelector<HTMLInputElement>('input[inputmode="email"]')!
  expect(input.type).toBe('text')
  expect(input.getAttribute('autocomplete')).toBe('off')
  expect(input.getAttribute('autocorrect')).toBe('off')
  expect(input.getAttribute('autocapitalize')).toBe('none')
})
async function submitInvite(dialog: HTMLDialogElement) {
  await act(async () => {
    dialog.querySelector('form')!.dispatchEvent(new browser.Event('submit', { bubbles: true, cancelable: true }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}
for (const role of ['owner', 'admin'] as const)
  test(`${role} invites with the permitted role and refetches`, async () => {
    request.mockImplementation((url: string, init?: RequestInit) =>
      init?.method === 'POST'
        ? Promise.resolve(Response.json({ id: 'new' }, { status: 201 }))
        : Promise.resolve(Response.json(apiInvitations)),
    )
    const dialog = await openInvite(role)
    expect(dialog.querySelector('h2')?.textContent).toBe(role === 'owner' ? 'Invite member' : 'Invite developer')
    expect(dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.disabled).toBe(true)
    if (role === 'owner') {
      expect(dialog.querySelector<HTMLInputElement>('input[value="developer"]')!.checked).toBe(true)
      await act(() => dialog.querySelector<HTMLInputElement>('input[value="admin"]')!.click())
    } else expect(dialog.querySelector('fieldset')).toBeNull()
    await enterInviteEmail(dialog, ' casey@acme.dev ')
    await submitInvite(dialog)
    const post = request.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'POST')!
    expect(post[0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations')
    expect(JSON.parse((post[1] as RequestInit).body as string)).toEqual({
      email: 'casey@acme.dev',
      role: role === 'owner' ? 'admin' : 'developer',
    })
    expect(dialog.open).toBe(false)
    expect(request.mock.calls.filter(([, init]) => !(init as RequestInit | undefined)?.method).length).toBeGreaterThan(
      1,
    )
  })
test('an invitation sent while the list first loads shows after the old load finishes', async () => {
  let finishFirstLoad: (response: Response) => void = () => {}
  let loads = 0
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'POST') return Promise.resolve(Response.json({ id: 'new' }, { status: 201 }))
    loads += 1
    if (loads === 1) return new Promise<Response>((resolve) => { finishFirstLoad = resolve })
    return Promise.resolve(Response.json([...apiInvitations, { id: 'invitation-riley', email: 'riley@acme.dev', role: 'developer', status: 'pending', expiresAt: hoursFromNow(7 * 24) }]))
  })
  const dialog = await openInvite()
  await enterInviteEmail(dialog, 'riley@acme.dev')
  await submitInvite(dialog)
  await act(async () => {
    finishFirstLoad(Response.json(apiInvitations))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(tableRows().map(([email]) => email)).toContain('riley@acme.dev')
})
for (const [status, code, message, expected] of [
  [409, 'ALREADY_MEMBER', '', 'casey@acme.dev is already a member.'],
  [409, 'INVITATION_EXISTS', '', 'casey@acme.dev already has a pending invitation.'],
  [400, 'INVALID_EMAIL', 'Enter a valid email address.', 'Enter a valid email address.'],
] as const)
  test(`${code} shows and clears an email error`, async () => {
    request.mockImplementation((url: string, init?: RequestInit) =>
      init?.method === 'POST'
        ? Promise.resolve(Response.json({ error: { code, message } }, { status }))
        : Promise.resolve(Response.json(apiInvitations)),
    )
    const dialog = await openInvite()
    await enterInviteEmail(dialog, 'casey@acme.dev')
    await submitInvite(dialog)
    expect(dialog.querySelector('.invite-email-error')?.textContent).toBe(expected)
    expect(dialog.querySelector('input[inputmode="email"]')?.getAttribute('aria-invalid')).toBe('true')
    await enterInviteEmail(dialog, 'new@acme.dev')
    expect(dialog.querySelector('.invite-email-error')).toBeNull()
  })
for (const kind of ['limit', 'server', 'network', 'signed out'] as const)
  test(`${kind} invitation failure is handled`, async () => {
    request.mockImplementation((url: string, init?: RequestInit) => {
      if (url.includes('/refresh')) return Promise.resolve(new Response(null, { status: 401 }))
      if (init?.method !== 'POST') return Promise.resolve(Response.json(apiInvitations))
      if (kind === 'network') return Promise.reject(new Error('offline'))
      if (kind === 'signed out') return Promise.resolve(new Response(null, { status: 401 }))
      return Promise.resolve(
        Response.json(
          {
            error: { code: kind === 'limit' ? 'INVITATION_LIMIT_REACHED' : 'INTERNAL_ERROR', message: 'Limit reached' },
          },
          { status: kind === 'limit' ? 429 : 500 },
        ),
      )
    })
    const dialog = await openInvite()
    await enterInviteEmail(dialog, 'casey@acme.dev')
    await submitInvite(dialog)
    if (kind === 'signed out') expect(onSignedOut).toHaveBeenCalledTimes(1)
    else
      expect(dialog.querySelector('[role="alert"]')?.textContent).toBe(
        kind === 'limit' ? 'Limit reached' : 'Could not send the invitation. Try again.',
      )
  })

async function resend(email = 'morgan@acme.dev') {
  const row = [...container.querySelectorAll('tbody tr')].find((item) => item.textContent?.includes(email))!
  const menu = row.querySelector<HTMLElement>('[popover]')!
  menu.hidePopover = () => {}
  await act(async () => {
    [...row.querySelectorAll('button')].find((button) => button.textContent === 'Resend invitation')!.click()
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}

// Figma People · Invitations › Resend invitation: the Owner picks the role, then sends.
async function confirmResend(role?: 'Admin' | 'Developer', button = 'Resend') {
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  if (role) {
    const radio = [...dialog.querySelectorAll('label')].find((label) => label.textContent === role)!.querySelector('input')!
    await act(() => radio.click())
  }
  await act(async () => {
    [...dialog.querySelectorAll('button')].find((item) => item.textContent === button)!.click()
    await new Promise((resolve) => setTimeout(resolve, 700))
  })
}

function posts() {
  return request.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === 'POST')
}

test('the Owner renews an expired invitation with the role picked in the Resend dialog', async () => {
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? Promise.resolve(new Response(null, { status: 201 }))
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('owner')
  await resend()
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('h2')?.textContent).toBe('Resend invitation to morgan@acme.dev')
  expect([...dialog.querySelectorAll<HTMLInputElement>('input[type="radio"]')].map((radio) => radio.checked)).toEqual([false, true])
  expect(posts()).toHaveLength(0)
  await confirmResend('Admin')
  expect(posts()).toHaveLength(1)
  expect(posts()[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations')
  expect(JSON.parse((posts()[0][1] as RequestInit).body as string)).toEqual({ email: 'morgan@acme.dev', role: 'admin' })
  expect(request.mock.calls.length).toBeGreaterThan(2)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('cancelling the Resend dialog sends nothing', async () => {
  await renderInvitations('owner')
  await resend()
  await confirmResend('Admin', 'Cancel')
  expect(posts()).toHaveLength(0)
  expect(container.querySelector('dialog[open]')).toBeNull()
  // Reopening starts again from the invitation's role.
  await resend()
  const radios = [...container.querySelectorAll<HTMLInputElement>('dialog[open] input[type="radio"]')]
  expect(radios.map((radio) => radio.checked)).toEqual([false, true])
})

test('an Admin renews an expired Developer invitation without a dialog', async () => {
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? Promise.resolve(new Response(null, { status: 201 }))
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('admin')
  await resend()
  expect(JSON.parse((posts()[0][1] as RequestInit).body as string)).toEqual({ email: 'morgan@acme.dev', role: 'developer' })
  expect(request.mock.calls.length).toBeGreaterThan(2)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('a second invitation resends while the first is still sending', async () => {
  const riley = { id: 'invitation-riley', email: 'riley@acme.dev', role: 'developer', status: 'expired', expiresAt: hoursFromNow(-2) }
  const responses: Array<(response: Response) => void> = []
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? new Promise<Response>((resolve) => { responses.push(resolve) })
    : Promise.resolve(Response.json([...apiInvitations, riley])))
  await renderInvitations('admin')
  await resend('morgan@acme.dev')
  await resend('riley@acme.dev')
  expect(posts().map(([, init]) => JSON.parse((init as RequestInit).body as string).email)).toEqual(['morgan@acme.dev', 'riley@acme.dev'])
  await act(async () => {
    for (const respond of responses) respond(new Response(null, { status: 201 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
})

test('resending the same invitation again while it is sending sends another request', async () => {
  const responses: Array<(response: Response) => void> = []
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? new Promise<Response>((resolve) => { responses.push(resolve) })
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('admin')
  await resend()
  await resend()
  expect(posts()).toHaveLength(2)
  await act(async () => {
    responses[0](new Response(null, { status: 201 }))
    responses[1](Response.json({ error: { code: 'INVITATION_EXISTS', message: 'Pending' } }, { status: 409 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('a resend that finds a pending invitation refetches without a failure dialog', async () => {
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? Promise.resolve(Response.json({ error: { code: 'INVITATION_EXISTS', message: 'Pending' } }, { status: 409 }))
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('admin')
  await resend()
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(request.mock.calls.length).toBeGreaterThan(2)
})

test('a resend for an email that is now a member shows the failure dialog', async () => {
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? Promise.resolve(Response.json({ error: { code: 'ALREADY_MEMBER', message: 'Member' } }, { status: 409 }))
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('admin')
  await resend()
  expect(container.querySelector('dialog[open] h2')?.textContent).toBe("Couldn't resend invitation")
})

// Figma People · Invitations › Resent: a pending invitation is emailed again and a toast confirms it.
function mockPendingResend(response: () => Promise<Response>) {
  request.mockImplementation((url: string, init?: RequestInit) => init?.method === 'POST'
    ? response()
    : url.includes('/refresh') ? Promise.resolve(new Response(null, { status: 401 })) : Promise.resolve(Response.json(apiInvitations)))
}

function toastText() {
  return container.querySelector('.toast-region[role="status"]')?.textContent ?? null
}

for (const role of ['owner', 'admin'] as const) {
  test(`the ${role === 'owner' ? 'Owner' : 'Admin'} resends a pending invitation without a dialog and sees a toast`, async () => {
    mockPendingResend(() => Promise.resolve(new Response(null, { status: 204 })))
    await renderInvitations(role)
    expect(toastText()).toBe('')
    await resend('casey@acme.dev')
    expect(posts()).toHaveLength(1)
    expect(posts()[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations/invitation-casey/resend')
    expect((posts()[0][1] as RequestInit).body).toBeUndefined()
    expect(container.querySelector('dialog[open]')).toBeNull()
    expect(toastText()).toBe('Invitation sent to casey@acme.dev')
  })
}

test('the resend toast hides after 4 seconds', async () => {
  mockPendingResend(() => Promise.resolve(new Response(null, { status: 204 })))
  await renderInvitations('owner')
  await resend('casey@acme.dev')
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 3_900)) })
  expect(container.querySelector('.toast')?.hasAttribute('data-closing')).toBe(false)
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 300)) })
  expect(container.querySelector('.toast')).toBeNull()
  expect(container.querySelector('.toast-region[role="status"]')).not.toBeNull()
})

test('a second resend replaces the toast', async () => {
  mockPendingResend(() => Promise.resolve(new Response(null, { status: 204 })))
  await renderInvitations('owner')
  await resend('casey@acme.dev')
  await resend('taylor@acme.dev')
  expect(container.querySelectorAll('.toast')).toHaveLength(1)
  expect(toastText()).toBe('Invitation sent to taylor@acme.dev')
})

// Figma People · Invitations › Resend too soon: retrying cannot succeed, so the dialog has Close only.
test('resending within 24 hours shows the API message without Retry or Request ID', async () => {
  mockPendingResend(() => Promise.resolve(Response.json(
    { error: { code: 'INVITATION_RESEND_TOO_SOON', message: 'This invitation was sent less than 24 hours ago. Try again later.' } },
    { status: 429, headers: { 'X-Request-ID': 'req-1' } },
  )))
  await renderInvitations('owner')
  await resend('casey@acme.dev')
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('h2')?.textContent).toBe("Couldn't resend invitation")
  expect(document.getElementById(dialog.getAttribute('aria-describedby') ?? '')).toBe(dialog.querySelector('p'))
  expect(dialog.querySelector('.save-failed-body p')?.textContent).toBe('This invitation was sent less than 24 hours ago. Try again later.')
  expect(dialog.querySelector('code')).toBeNull()
  expect([...dialog.querySelectorAll('button')].map((button) => button.textContent)).toEqual(['Close'])
  expect(toastText()).toBe('')
})

test('resending an invitation that expired meanwhile refetches the list and shows the API message', async () => {
  mockPendingResend(() => Promise.resolve(Response.json(
    { error: { code: 'INVITATION_EXPIRED', message: 'This invitation has expired. Invite the email address again to renew it.' } },
    { status: 409 },
  )))
  await renderInvitations('owner')
  await resend('casey@acme.dev')
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('.save-failed-body p')?.textContent).toBe('This invitation has expired. Invite the email address again to renew it.')
  expect([...dialog.querySelectorAll('button')].map((button) => button.textContent)).toEqual(['Close'])
  expect(request.mock.calls.filter(([url, init]) => url === 'https://api.keysy.net/v0/orgs/org-1/invitations' && !(init as RequestInit | undefined)?.method)).toHaveLength(2)
})

// The Owner may have made the invitation Admin, so the row the Admin sees is stale.
test('a forbidden pending resend refetches the invitation list', async () => {
  mockPendingResend(() => Promise.resolve(Response.json(
    { error: { code: 'INVITATION_FORBIDDEN', message: 'You cannot resend this invitation.' } },
    { status: 403 },
  )))
  await renderInvitations('admin')
  await resend('casey@acme.dev')
  expect(container.querySelector('dialog[open] .save-failed-body p')?.textContent).toBe('You cannot resend this invitation.')
  expect(request.mock.calls.filter(([url, init]) => url === 'https://api.keysy.net/v0/orgs/org-1/invitations' && !(init as RequestInit | undefined)?.method)).toHaveLength(2)
})

for (const kind of ['server', 'limit', 'network'] as const) {
  test(`a pending resend ${kind} failure offers Retry, which resends`, async () => {
    let calls = 0
    mockPendingResend(() => {
      calls += 1
      if (calls > 1) return Promise.resolve(new Response(null, { status: 204 }))
      if (kind === 'network') return Promise.reject(new Error('offline'))
      return Promise.resolve(Response.json(
        { error: { code: kind === 'limit' ? 'INVITATION_LIMIT_REACHED' : 'INTERNAL_ERROR', message: 'Limit reached' } },
        { status: kind === 'limit' ? 429 : 500, headers: { 'X-Request-ID': 'req-1' } },
      ))
    })
    await renderInvitations('admin')
    await resend('casey@acme.dev')
    const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
    expect(dialog.querySelector('.save-failed-body p')?.textContent).toBe(kind === 'limit'
      ? 'Limit reached'
      : "Keysy couldn't send the invitation to casey@acme.dev. Try again in a moment.")
    expect(dialog.querySelector('code')?.textContent ?? null).toBe(kind === 'network' ? null : 'req-1')
    await act(async () => {
      [...dialog.querySelectorAll('button')].find((button) => button.textContent === 'Retry')!.click()
      await new Promise((resolve) => setTimeout(resolve, 700))
    })
    expect(posts().map(([url]) => url)).toEqual([
      'https://api.keysy.net/v0/orgs/org-1/invitations/invitation-casey/resend',
      'https://api.keysy.net/v0/orgs/org-1/invitations/invitation-casey/resend',
    ])
    expect(container.querySelector('dialog[open]')).toBeNull()
    expect(toastText()).toBe('Invitation sent to casey@acme.dev')
  })
}

test('a pending resend that finds the session gone signs out', async () => {
  mockPendingResend(() => Promise.resolve(new Response(null, { status: 401 })))
  await renderInvitations('owner')
  await resend('casey@acme.dev')
  expect(onSignedOut).toHaveBeenCalledTimes(1)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

for (const kind of ['server', 'limit', 'network', 'signed out'] as const) {
  test(`resend handles ${kind} failure`, async () => {
    request.mockImplementation((url: string, init?: RequestInit) => {
      if (url.includes('/refresh')) return Promise.resolve(new Response(null, { status: 401 }))
      if (init?.method !== 'POST') return Promise.resolve(Response.json(apiInvitations))
      if (kind === 'network') return Promise.reject(new Error('offline'))
      if (kind === 'signed out') return Promise.resolve(new Response(null, { status: 401 }))
      return Promise.resolve(Response.json({ error: { code: 'INVITATION_LIMIT_REACHED', message: 'Limit reached' } }, {
        status: kind === 'limit' ? 429 : 500,
        headers: { 'X-Request-ID': 'req-1' },
      }))
    })
    await renderInvitations('owner')
    await resend()
    await confirmResend('Admin')
    const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')
    if (kind === 'signed out') {
      expect(onSignedOut).toHaveBeenCalledTimes(1)
      expect(dialog).toBeNull()
      return
    }
    expect(dialog?.querySelector('h2')?.textContent).toBe("Couldn't resend invitation")
    expect(dialog?.querySelector('.save-failed-body p')?.textContent).toBe(kind === 'limit'
      ? 'Limit reached'
      : "Keysy couldn't send the invitation to morgan@acme.dev. Try again in a moment.")
    expect(dialog?.querySelector('code')?.textContent ?? null).toBe(kind === 'network' ? null : 'req-1')
    if (kind === 'server') {
      await act(async () => {
        [...dialog!.querySelectorAll('button')].find((button) => button.textContent === 'Retry')!.click()
        await new Promise((resolve) => setTimeout(resolve, 700))
      })
      expect(posts()).toHaveLength(2)
      expect(JSON.parse((posts()[1][1] as RequestInit).body as string)).toEqual({ email: 'morgan@acme.dev', role: 'admin' })
    }
  })
}

test('a second resend failure waits until the first failure dialog closes', async () => {
  const riley = { id: 'invitation-riley', email: 'riley@acme.dev', role: 'developer', status: 'expired', expiresAt: hoursFromNow(-2) }
  const responses: Array<(response: Response) => void> = []
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? new Promise<Response>((resolve) => { responses.push(resolve) })
    : Promise.resolve(Response.json([...apiInvitations, riley])))
  await renderInvitations('admin')
  await resend('morgan@acme.dev')
  await resend('riley@acme.dev')
  await act(async () => {
    for (const id of ['req-morgan', 'req-riley']) responses.shift()!(new Response(null, { status: 500, headers: { 'X-Request-ID': id } }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  const failedDialog = () => container.querySelector<HTMLDialogElement>('dialog[open]')!
  const click = (label: string) => act(async () => {
    [...failedDialog().querySelectorAll('button')].find((button) => button.textContent === label)!.click()
    await new Promise((resolve) => setTimeout(resolve, 700))
  })
  expect(failedDialog().querySelector('code')?.textContent).toBe('req-morgan')
  await click('Close')
  expect(failedDialog().querySelector('code')?.textContent).toBe('req-riley')
  await click('Retry')
  expect(JSON.parse((posts()[2][1] as RequestInit).body as string)).toEqual({ email: 'riley@acme.dev', role: 'developer' })
  await act(async () => {
    responses.shift()!(new Response(null, { status: 201 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('a resend failure from the previous organization is dropped after the page remounts', async () => {
  let respond: (response: Response) => void = () => {}
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === 'POST'
    ? new Promise<Response>((resolve) => { respond = resolve })
    : Promise.resolve(Response.json(apiInvitations)))
  await renderInvitations('admin')
  await resend()
  // The router remounts organization pages when the organization ID changes.
  const other = { ...organization, id: 'org-2', role: 'admin' as const }
  await act(async () => root.render(
    <CurrentUserContext.Provider value={{ user, organizations: [other], organization: other, onSignedOut } as never}>
      <QueryClientProvider client={new QueryClient()}><InvitationList key="org-2" /></QueryClientProvider>
    </CurrentUserContext.Provider>,
  ))
  await act(async () => {
    respond(new Response(null, { status: 500 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  expect(container.querySelector('dialog[open]')).toBeNull()
  expect(posts()).toHaveLength(1)
})

async function chooseMenuItem(email: string, label: string) {
  const row = [...container.querySelectorAll('tbody tr')].find((item) => item.textContent?.includes(email))!
  const menu = row.querySelector<HTMLElement>('[popover]')!
  menu.hidePopover = () => {}
  await act(async () => {
    [...row.querySelectorAll('button')].find((button) => button.textContent === label)!.click()
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}

async function clickDialogButton(label: string) {
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  await act(async () => {
    [...dialog.querySelectorAll('button')].find((button) => button.textContent === label)!.click()
    await new Promise((resolve) => setTimeout(resolve, 700))
  })
}

function callsWith(method: string) {
  return request.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === method)
}

function listFetches() {
  return request.mock.calls.filter(([url, init]) => url === 'https://api.keysy.net/v0/orgs/org-1/invitations' && !(init as RequestInit | undefined)?.method)
}

function mockInvitationChange(method: string, response: () => Promise<Response>) {
  request.mockImplementation((_url: string, init?: RequestInit) => init?.method === method
    ? response()
    : Promise.resolve(Response.json(apiInvitations)))
}

// Figma People · Invitations › Change invitation role and Resend invitation: the title names the action, so the Role legend is only for screen readers.
test('the Change role and Resend dialogs keep the Role legend for screen readers only', async () => {
  await renderInvitations('owner')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  expect(container.querySelector('dialog[open] legend')?.className).toBe('visually-hidden')
  await clickDialogButton('Cancel')
  await resend()
  expect(container.querySelector('dialog[open] legend')?.className).toBe('visually-hidden')
})

test('the Owner changes the role of a pending invitation', async () => {
  mockInvitationChange('PATCH', () => Promise.resolve(Response.json({ ...apiInvitations[0], role: 'developer' })))
  await renderInvitations('owner')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('h2')?.textContent).toBe('Change role for taylor@acme.dev')
  expect([...dialog.querySelectorAll<HTMLInputElement>('input[type="radio"]')].map((radio) => radio.checked)).toEqual([true, false])
  await confirmResend('Developer', 'Change role')
  expect(callsWith('PATCH')).toHaveLength(1)
  expect(callsWith('PATCH')[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations/invitation-taylor')
  expect(JSON.parse((callsWith('PATCH')[0][1] as RequestInit).body as string)).toEqual({ role: 'developer' })
  expect(listFetches()).toHaveLength(2)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('reopening Change role starts from the invitation role', async () => {
  await renderInvitations('owner')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  await confirmResend('Developer', 'Cancel')
  expect(callsWith('PATCH')).toHaveLength(0)
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  expect([...container.querySelectorAll<HTMLInputElement>('dialog[open] input[type="radio"]')].map((radio) => radio.checked)).toEqual([true, false])
})

// The refetch after the change never finishes here, so only the PATCH response can show the new role.
test('a changed role shows at once and reopening Change role starts from it', async () => {
  let listLoads = 0
  request.mockImplementation((_url: string, init?: RequestInit) => {
    if (init?.method === 'PATCH') return Promise.resolve(Response.json({ ...apiInvitations[0], role: 'developer' }))
    listLoads += 1
    return listLoads === 1 ? Promise.resolve(Response.json(apiInvitations)) : new Promise<Response>(() => {})
  })
  await renderInvitations('owner')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  await confirmResend('Developer', 'Change role')
  const row = [...container.querySelectorAll('tbody tr')].find((item) => item.textContent?.includes('taylor@acme.dev'))!
  expect(row.querySelectorAll('td')[2].textContent).toBe('Developer')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  expect([...container.querySelectorAll<HTMLInputElement>('dialog[open] input[type="radio"]')].map((radio) => radio.checked)).toEqual([false, true])
  expect(listLoads).toBe(2)
})

// Each dialog counts its openings from 1, so the keys must also name the dialog.
test('reopening Change role after a Cancel invitation dialog leaves one Change role dialog', async () => {
  await renderInvitations('owner')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  await clickDialogButton('Cancel')
  await chooseMenuItem('casey@acme.dev', 'Cancel invitation')
  await clickDialogButton('Cancel')
  await chooseMenuItem('taylor@acme.dev', 'Change role')
  expect([...container.querySelectorAll('dialog h2')].filter((title) => title.textContent === 'Change role for taylor@acme.dev')).toHaveLength(1)
})

for (const kind of ['server', 'network'] as const) {
  test(`a role change ${kind} failure keeps the dialog open with an error`, async () => {
    mockInvitationChange('PATCH', () => kind === 'network' ? Promise.reject(new Error('offline')) : Promise.resolve(new Response(null, { status: 500 })))
    await renderInvitations('owner')
    await chooseMenuItem('taylor@acme.dev', 'Change role')
    await confirmResend('Developer', 'Change role')
    const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')
    expect(dialog?.querySelector('[role="alert"]')?.textContent).toBe('Could not change the role. Try again.')
    expect(listFetches()).toHaveLength(1)
  })
}

// Figma People · Invitations › Cancel invitation (Pending) and Delete invitation (Expired).
test('the Owner cancels a pending invitation after confirming', async () => {
  mockInvitationChange('DELETE', () => Promise.resolve(new Response(null, { status: 204 })))
  await renderInvitations('owner')
  await chooseMenuItem('casey@acme.dev', 'Cancel invitation')
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('h2')?.textContent).toBe('Cancel invitation?')
  expect(dialog.querySelector('p')?.textContent).toBe('The invitation for casey@acme.dev will be cancelled, and its link will stop working. You can invite this email again.')
  expect(document.getElementById(dialog.getAttribute('aria-describedby') ?? '')).toBe(dialog.querySelector('p'))
  expect([...dialog.querySelectorAll('button')].map((button) => button.textContent)).toEqual(['Cancel', 'Confirm'])
  expect(callsWith('DELETE')).toHaveLength(0)
  await clickDialogButton('Confirm')
  expect(callsWith('DELETE')).toHaveLength(1)
  expect(callsWith('DELETE')[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations/invitation-casey')
  expect(listFetches()).toHaveLength(2)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

test('an Admin deletes an expired Developer invitation after confirming', async () => {
  mockInvitationChange('DELETE', () => Promise.resolve(new Response(null, { status: 204 })))
  await renderInvitations('admin')
  await chooseMenuItem('morgan@acme.dev', 'Delete invitation')
  const dialog = container.querySelector<HTMLDialogElement>('dialog[open]')!
  expect(dialog.querySelector('h2')?.textContent).toBe('Delete invitation?')
  expect(dialog.querySelector('p')?.textContent).toBe('The expired invitation for morgan@acme.dev will be deleted. You can invite this email again.')
  expect(document.getElementById(dialog.getAttribute('aria-describedby') ?? '')).toBe(dialog.querySelector('p'))
  await clickDialogButton('Delete')
  expect(callsWith('DELETE')[0][0]).toBe('https://api.keysy.net/v0/orgs/org-1/invitations/invitation-morgan')
  expect(container.querySelector('dialog[open]')).toBeNull()
})

// The refetch after the delete never finishes here, so only the 204 can remove the row.
test('a deleted invitation leaves the list before the refetch', async () => {
  let listLoads = 0
  request.mockImplementation((_url: string, init?: RequestInit) => {
    if (init?.method === 'DELETE') return Promise.resolve(new Response(null, { status: 204 }))
    listLoads += 1
    return listLoads === 1 ? Promise.resolve(Response.json(apiInvitations)) : new Promise<Response>(() => {})
  })
  await renderInvitations('admin')
  await chooseMenuItem('morgan@acme.dev', 'Delete invitation')
  await clickDialogButton('Delete')
  expect(container.querySelector('tbody')?.textContent).not.toContain('morgan@acme.dev')
  expect(container.querySelector('#invitation-menu-invitation-morgan')).toBeNull()
  expect(listLoads).toBe(2)
})

test('closing the Cancel invitation dialog sends nothing', async () => {
  await renderInvitations('owner')
  await chooseMenuItem('casey@acme.dev', 'Cancel invitation')
  await clickDialogButton('Cancel')
  expect(callsWith('DELETE')).toHaveLength(0)
  expect(container.querySelector('dialog[open]')).toBeNull()
})

for (const status of [403, 404]) {
  test(`a ${status} cancel closes the dialog and refetches the invitations and organizations`, async () => {
    mockInvitationChange('DELETE', () => Promise.resolve(Response.json({ error: { code: 'X', message: 'X' } }, { status })))
    const client = new QueryClient()
    const invalidate = mock(client.invalidateQueries.bind(client))
    client.invalidateQueries = invalidate as never
    await renderInvitations('owner', client)
    await chooseMenuItem('casey@acme.dev', 'Cancel invitation')
    await clickDialogButton('Confirm')
    expect(container.querySelector('dialog[open]')).toBeNull()
    expect(invalidate.mock.calls.map(([filters]) => (filters as { queryKey: unknown[] }).queryKey)).toEqual([
      ['invitations', 'user-id', 'org-1'],
      ['organizations', 'user-id'],
    ])
  })
}

for (const kind of ['server', 'network'] as const) {
  test(`a cancel ${kind} failure keeps the dialog open with an error`, async () => {
    mockInvitationChange('DELETE', () => kind === 'network' ? Promise.reject(new Error('offline')) : Promise.resolve(new Response(null, { status: 500 })))
    await renderInvitations('owner')
    await chooseMenuItem('morgan@acme.dev', 'Delete invitation')
    await clickDialogButton('Delete')
    expect(container.querySelector('dialog[open] [role="alert"]')?.textContent).toBe('Could not delete the invitation. Try again.')
  })
}

test('a cancel that finds the session gone signs out', async () => {
  request.mockImplementation((url: string, init?: RequestInit) => {
    if (url.includes('/refresh')) return Promise.resolve(new Response(null, { status: 401 }))
    return init?.method === 'DELETE' ? Promise.resolve(new Response(null, { status: 401 })) : Promise.resolve(Response.json(apiInvitations))
  })
  await renderInvitations('owner')
  await chooseMenuItem('casey@acme.dev', 'Cancel invitation')
  await clickDialogButton('Confirm')
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})
