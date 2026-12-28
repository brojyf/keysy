import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, mock, setSystemTime, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { CurrentUserContext } from '../src/components/current-user'
import LoadingSkeleton from '../src/components/loading-skeleton'
import AuditLogPage from '../src/pages/audit-log'
import { parseAuditLogPage } from '../src/lib/audit-log-queries'
import { formatEventTimestamp } from '../src/lib/audit-log-format'
import { testLoadFailed } from './load-failed-cases'

let browser: Window
let root: Root
let container: HTMLDivElement
let request: ReturnType<typeof mock>
let onSignedOut: ReturnType<typeof mock>
const originalFetch = globalThis.fetch
const originalAPIURL = process.env.VITE_API_URL
const originalAuthURL = process.env.VITE_AUTH_URL
const now = '2026-11-30T23:00:00.000Z'
const organization = { id: 'org-1', name: 'platform', role: 'owner' as const, memberCount: 1 }
const user = { id: 'user-id', email: 'jordan@acme.dev', displayName: 'Jordan', agentAutoApply: false, memberships: [] }
const event = { id: 'event-1', occurredAt: '2026-11-30T22:58:00.000Z', actorEmail: 'alex@example.com', action: 'member_joined', target: 'sam@example.com', details: { role: 'admin' } }
const empty = { events: [], total: 0, totalCapped: false, nextCursor: null }

beforeEach(() => {
  setSystemTime(new Date(now))
  process.env.VITE_API_URL = 'https://api.keysy.net'
  process.env.VITE_AUTH_URL = 'https://auth.keysy.net'
  request = mock(() => Promise.resolve(Response.json(empty)))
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
  setSystemTime()
  await browser.happyDOM.close()
})

async function settle(ms = 20) { await act(async () => { await new Promise((resolve) => setTimeout(resolve, ms)) }) }
async function render(org = organization) {
  const currentUser = { user, organization: org, organizations: [org], onSignedOut } as never
  await act(() => root.render(<CurrentUserContext.Provider value={currentUser}><QueryClientProvider client={new QueryClient()}><AuditLogPage /></QueryClientProvider></CurrentUserContext.Provider>))
  await settle()
}
function input() { return container.querySelector<HTMLInputElement>('input[aria-label="Search audit log"]')! }
async function type(value: string) {
  await act(() => {
    input().focus()
    Object.getOwnPropertyDescriptor(browser.HTMLInputElement.prototype, 'value')!.set!.call(input(), value)
    input().dispatchEvent(new browser.Event('input', { bubbles: true }))
  })
}
async function enter() { await act(() => input().dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Enter', keyCode: 13, which: 13, bubbles: true }) as unknown as Event)); await settle() }
async function click(selector: string) { await act(() => container.querySelector<HTMLButtonElement>(selector)!.click()); await settle() }
function urls() { return request.mock.calls.map((call) => new URL(call[0] as string)) }

test('Audit log skeleton shows five columns', async () => {
  await act(() => root.render(<LoadingSkeleton pathname="/audit-log" />))
  const search = container.querySelector<HTMLElement>('.skeleton-audit-search')!
  expect([search.style.width, search.style.height]).toEqual(['650px', '32px'])
  const header = container.querySelector('.skeleton-table-header')!
  expect(header.children).toHaveLength(5)
  expect(header.getAttribute('style')).toContain('minmax(0, 110fr) minmax(0, 190fr) minmax(0, 180fr) minmax(0, 170fr) minmax(0, 288fr)')
  expect([...container.querySelectorAll('.skeleton-table-row')].map((row) => row.children.length)).toEqual([5, 5, 5, 5, 5, 5])
})

test('Audit log skeleton bones fit their cells in the 940px table', async () => {
  await act(() => root.render(<LoadingSkeleton pathname="/audit-log" />))
  const fractions = [...container.querySelector('.skeleton-table-header')!.getAttribute('style')!.matchAll(/(\d+)fr/g)].map((match) => Number(match[1]))
  const total = fractions.reduce((sum, fraction) => sum + fraction, 0)
  for (const row of container.querySelectorAll('.skeleton-table-header, .skeleton-table-row')) {
    ;[...row.children].forEach((cell, column) => {
      for (const bone of cell.querySelectorAll<HTMLElement>('.skeleton-bone')) {
        expect(parseFloat(bone.style.width)).toBeLessThanOrEqual((938 * fractions[column]) / total - 28)
      }
    })
  }
})

test('Audit log table columns match the skeleton columns', async () => {
  await render()
  const widths = [...container.querySelectorAll<HTMLElement>('.audit-log-table col')].map((col) => parseFloat(col.style.width))
  ;[110, 190, 180, 170, 288].forEach((pixels, column) => expect((widths[column] * 938) / 100).toBeCloseTo(pixels, 1))
})

test('loads the table skeleton and renders API rows and timestamp', async () => {
  let resolve!: (response: Response) => void
  request.mockImplementation(() => new Promise<Response>((done) => { resolve = done }))
  await render()
  expect(container.querySelector('table')).toBeNull()
  expect(container.querySelector('p[role="status"]')?.textContent).toBe('Loading audit log...')
  await act(() => resolve(Response.json({ ...empty, events: [event], total: 1 })))
  await settle()
  expect(urls()[0].pathname + urls()[0].search).toBe(`/v0/orgs/org-1/audit-log?to=${encodeURIComponent(now)}`)
  expect([...container.querySelectorAll('th')].map((th) => th.textContent)).toEqual(['Time', 'Actor', 'Action', 'Target', 'Details'])
  expect([...container.querySelectorAll('tbody td')].map((td) => td.textContent)).toEqual(['2 min ago', 'alex@example.com', 'Added member', 'sam@example.com', 'Admin'])
  expect(container.querySelector('.audit-log-time')?.getAttribute('data-tooltip')).toBe(formatEventTimestamp(event.occurredAt))
  await act(() => document.dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Escape' }) as unknown as Event))
  expect(container.querySelector('.audit-log-time')?.hasAttribute('data-tooltip-dismissed')).toBe(true)
})

test('empty messages reflect committed search', async () => {
  await render()
  expect(container.textContent).toContain('No records yet.')
  await type('alex'); await enter()
  expect(container.textContent).toContain('No records match your search.')
})

test('503 displays an alert and 401 signs out', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 503 })))
  await render()
  expect(container.querySelector('[role="alert"] h2')?.textContent).toBe('Could not load the audit log')
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 401 })))
  await type('alex'); await enter()
  expect(onSignedOut).toHaveBeenCalledTimes(1)
})

test('free text waits 300 ms before searching', async () => {
  await render()
  await type('alex')
  await settle(150)
  expect(request).toHaveBeenCalledTimes(1)
  await settle(200)
  expect(request).toHaveBeenCalledTimes(2)
  expect(urls()[1].searchParams.get('q')).toBe('alex')
})

test('chips commit, remove, and clear', async () => {
  await render()
  await type('actor:alex'); await enter()
  expect(container.querySelector('.audit-log-chip')?.textContent).toBe('actor:alex')
  expect(urls().at(-1)?.searchParams.get('actor')).toBe('alex')
  await click('[aria-label="Remove actor:alex"]')
  expect(urls().at(-1)?.searchParams.has('actor')).toBe(false)
  await type('actor:alex'); await enter()
  await click('[aria-label="Clear search"]')
  expect(container.querySelector('.audit-log-chip')).toBeNull()
  expect(urls().at(-1)?.searchParams.has('actor')).toBe(false)
})

test('removing a chip keeps free text typed during the debounce', async () => {
  const backspace = () => act(() => input().dispatchEvent(new browser.KeyboardEvent('keydown', { key: 'Backspace', bubbles: true }) as unknown as Event))
  await render()
  await type('actor:alex'); await enter()
  await type('sam')
  await click('[aria-label="Remove actor:alex"]')
  expect(urls().at(-1)?.searchParams.has('actor')).toBe(false)
  expect(urls().at(-1)?.searchParams.get('q')).toBe('sam')
  await type('actor:alex'); await enter()
  await type('sam'); await settle(350)
  await type('')
  await backspace(); await settle()
  expect(urls().at(-1)?.searchParams.has('actor')).toBe(false)
  expect(urls().at(-1)?.searchParams.has('q')).toBe(false)
})

test('invalid filter does not request', async () => {
  await render()
  await type('action:foo'); await enter()
  expect(input().getAttribute('aria-invalid')).toBe('true')
  expect(container.querySelector('.audit-log-search-error')?.textContent).toBe('Invalid')
  expect(request).toHaveBeenCalledTimes(1)
})

test('free text over 512 characters shows Invalid while typing', async () => {
  await render()
  await type('a'.repeat(512)); await settle(350)
  expect(urls().at(-1)?.searchParams.get('q')).toBe('a'.repeat(512))
  expect(input().getAttribute('aria-invalid')).toBeNull()
  await type('a'.repeat(513))
  expect(input().getAttribute('aria-invalid')).toBe('true')
  expect(container.querySelector('.audit-log-search-error')?.textContent).toBe('Invalid')
  await settle(350)
  expect(request).toHaveBeenCalledTimes(2)
  await type('a'.repeat(512))
  expect(input().getAttribute('aria-invalid')).toBeNull()
})

test('suggestions offer keys and time values with seven day bounds', async () => {
  await render()
  await act(() => input().focus())
  expect([...container.querySelectorAll('.audit-log-suggestion-text')].map((item) => item.textContent)).toEqual(['actor:', 'action:', 'time:'])
  await type('time:')
  expect(container.querySelectorAll('[role="option"]')).toHaveLength(4)
  const option = [...container.querySelectorAll<HTMLElement>('[role="option"]')].find((item) => item.textContent?.startsWith('time:7d'))!
  await act(() => option.click()); await settle()
  expect(container.querySelector('.audit-log-chip')?.textContent).toBe('time:7d')
  const params = urls().at(-1)!.searchParams
  expect(Date.parse(params.get('to')!) - Date.parse(params.get('from')!)).toBe(7 * 24 * 60 * 60 * 1000)
})

test('cursor paging keeps snapshot, supports previous, and hides one-page footer', async () => {
  request.mockImplementation((url: string) => Promise.resolve(Response.json({ events: [event], total: 25, totalCapped: false, nextCursor: new URL(url).searchParams.has('after') ? null : 'cursor-1' })))
  await render()
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('1 of 3')
  expect(container.querySelector<HTMLButtonElement>('[aria-label="Previous page"]')?.disabled).toBe(true)
  const snapshot = urls()[0].searchParams.get('to')
  await click('[aria-label="Next page"]')
  expect(urls().at(-1)?.searchParams.get('after')).toBe('cursor-1')
  expect(urls().at(-1)?.searchParams.get('to')).toBe(snapshot)
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('2 of 3')
  await click('[aria-label="Previous page"]')
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('1 of 3')
  expect(urls().at(-1)?.searchParams.has('after')).toBe(false)
})

test('capped pagination and single-page footer', async () => {
  request.mockImplementation(() => Promise.resolve(Response.json({ events: [event], total: 100, totalCapped: true, nextCursor: 'cursor' })))
  await render()
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('1 of 10+')
  request.mockImplementation(() => Promise.resolve(Response.json({ ...empty, events: [event], total: 1 })))
  await type('alex'); await enter()
  expect(container.querySelector('.audit-log-pagination')).toBeNull()
})

test('a failed page keeps Previous and retries the same page', async () => {
  let failNext = true
  request.mockImplementation((url: string) => {
    if (!new URL(url).searchParams.has('after')) return Promise.resolve(Response.json({ events: [event], total: 25, totalCapped: false, nextCursor: 'cursor-1' }))
    if (failNext) return Promise.resolve(new Response(null, { status: 503 }))
    return Promise.resolve(Response.json({ events: [{ ...event, id: 'event-2', actorEmail: 'kim@example.com' }], total: 25, totalCapped: false, nextCursor: 'cursor-2' }))
  })
  await render()
  await click('[aria-label="Next page"]')
  expect(container.querySelector('[role="alert"] h2')?.textContent).toBe('Could not load the audit log')
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('')
  expect(container.querySelector<HTMLButtonElement>('[aria-label="Previous page"]')?.disabled).toBe(false)
  expect(container.querySelector<HTMLButtonElement>('[aria-label="Next page"]')?.disabled).toBe(true)
  failNext = false
  await click('.load-failed .button')
  expect(urls().at(-1)?.searchParams.get('after')).toBe('cursor-1')
  expect(container.querySelector('tbody')?.textContent).toContain('kim@example.com')
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('2 of 3')
})

test('keeps rows while the next page loads and disables Next', async () => {
  let resolveNext!: (response: Response) => void
  request.mockImplementation((url: string) => new URL(url).searchParams.has('after')
    ? new Promise<Response>((resolve) => { resolveNext = resolve })
    : Promise.resolve(Response.json({ events: [event], total: 25, totalCapped: false, nextCursor: 'cursor' })))
  await render()
  await click('[aria-label="Next page"]')
  expect(container.querySelector('tbody')?.textContent).toContain('alex@example.com')
  expect(container.querySelector<HTMLButtonElement>('[aria-label="Next page"]')?.disabled).toBe(true)
  await act(() => resolveNext(Response.json({ ...empty, events: [event], total: 25 })))
  await settle()
})

test('switching organizations resets search and paging', async () => {
  const client = new QueryClient()
  const show = async (org: typeof organization) => {
    const currentUser = { user, organization: org, organizations: [org], onSignedOut } as never
    await act(() => root.render(<CurrentUserContext.Provider value={currentUser}><QueryClientProvider client={client}><AuditLogPage /></QueryClientProvider></CurrentUserContext.Provider>))
    await settle()
  }
  request.mockImplementation(() => Promise.resolve(Response.json({ events: [event], total: 25, totalCapped: false, nextCursor: 'cursor' })))
  await show(organization)
  await type('actor:alex'); await enter()
  await click('[aria-label="Next page"]')
  await show({ ...organization, id: 'org-2' })
  expect(container.querySelector('.audit-log-chip')).toBeNull()
  expect(container.querySelector('.audit-log-pagination')?.textContent).toBe('1 of 3')
  expect(urls().at(-1)?.pathname).toBe('/v0/orgs/org-2/audit-log')
  expect([...urls().at(-1)!.searchParams.keys()]).toEqual(['to'])
})

test('secret rows expand with the button or row and show sorted groups', async () => {
  const multi = { ...event, id: 'multi', action: 'secrets_updated', target: '/prod', details: { added: ['Z', 'A'], renamed: [{ from: 'OLD', to: 'NEW' }], deleted: ['D'] } }
  const single = { ...event, id: 'single', action: 'secrets_updated', target: null, details: { changed: ['KEY'] } }
  request.mockImplementation(() => Promise.resolve(Response.json({ ...empty, events: [multi, single], total: 2 })))
  await render()
  const rows = container.querySelectorAll('tbody tr')
  expect(rows[0].textContent).toContain('4 changes')
  expect(rows[1].textContent).toContain('Updated secret-KEY')
  expect(rows[1].querySelector('button')).toBeNull()
  await click('[aria-label="Show changes"]')
  expect(rows[0].querySelector('button')?.getAttribute('aria-expanded')).toBe('true')
  expect([...rows[0].querySelectorAll('.audit-log-secret-group')].map((group) => group.textContent)).toEqual(['AddedAZ', 'RenamedOLD → NEW', 'DeletedD'])
  await act(() => (rows[0] as HTMLElement).click())
  expect(rows[0].querySelector('button')?.getAttribute('aria-expanded')).toBe('false')
})

test('parses target and rejects invalid target and secret details', () => {
  const event = { id: '1', occurredAt: '2026-11-30T22:58:00Z', action: 'secrets_updated', actorEmail: 'a@example.com', target: '/prod', details: { added: ['A'], renamed: [{ from: 'B', to: 'C' }] } }
  const page = (item: unknown) => ({ events: [item], total: 1, totalCapped: false, nextCursor: null })
  expect(parseAuditLogPage(page(event)).events[0].target).toBe('/prod')
  expect(parseAuditLogPage(page({ ...event, target: null })).events[0].target).toBeNull()
  for (const item of [
    { ...event, target: 42 }, { ...event, target: undefined },
    { ...event, details: { added: [1] } }, { ...event, details: { changed: 'A' } },
    { ...event, details: { deleted: [null] } }, { ...event, details: { renamed: [{ from: 'A' }] } },
    { ...event, details: { renamed: [null] } },
  ]) expect(() => parseAuditLogPage(page(item))).toThrow()
})

test('long free text is sent on Enter', async () => {
  await render()
  await type('a'.repeat(300)); await enter()
  expect(urls().at(-1)?.searchParams.get('q')).toBe('a'.repeat(300))
  expect(input().getAttribute('aria-invalid')).toBeNull()
})

test('rename and value change render as one secret without a button', async () => {
  const single = { ...event, action: 'secrets_updated', details: { renamed: [{ from: 'OLD', to: 'NEW' }], changed: ['NEW'] } }
  request.mockImplementation(() => Promise.resolve(Response.json({ ...empty, events: [single], total: 1 })))
  await render()
  const row = container.querySelector('tbody tr')!
  expect(row.textContent).toContain('Updated secret')
  expect(row.textContent).toContain('OLD → NEW')
  expect(row.querySelector('button')).toBeNull()
})

testLoadFailed('Audit log', {
  heading: 'Could not load the audit log',
  container: () => container,
  load: async (respond) => { request.mockImplementation(respond); await render() },
  recover: () => request.mockImplementation(() => Promise.resolve(Response.json({ ...empty, events: [event], total: 1 }))),
  expectContent: () => expect(container.querySelector('tbody')?.textContent).toContain('alex@example.com'),
})

test('a load failure keeps the header and the search box and drops the table', async () => {
  request.mockImplementation(() => Promise.resolve(new Response(null, { status: 500 })))
  await render()
  expect(container.querySelector('h1')?.textContent).toBe('Audit log')
  expect(input()).not.toBeNull()
  expect(container.querySelector('table')).toBeNull()
})

test('a moved secret shows its key, source folder, and destination', async () => {
  const single = { ...event, id: 'single', action: 'secret_moved', target: 'production/api', details: { keys: ['API_KEY'], to: 'production/worker' } }
  const multi = { ...event, id: 'multi', action: 'secret_moved', target: 'production/api', details: { keys: ['B', 'A'], to: 'web' } }
  request.mockImplementation(() => Promise.resolve(Response.json({ ...empty, events: [single, multi], total: 2 })))
  await render()
  const rows = container.querySelectorAll('tbody tr')
  expect([...rows[0].querySelectorAll('td')].slice(2).map((cell) => cell.textContent)).toEqual(['Moved secret', 'production/api', 'API_KEY → production/worker'])
  expect(rows[0].querySelector('.audit-log-code')?.textContent).toBe('production/api')
  expect(rows[1].textContent).toContain('Moved secrets')
  expect(rows[1].textContent).toContain('2 secrets → web')
  await click('[aria-label="Show changes"]')
  expect(rows[1].querySelector('.audit-log-secret-group')?.textContent).toBe('MovedAB')
})
