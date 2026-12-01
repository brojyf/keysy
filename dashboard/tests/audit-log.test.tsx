import { Window } from 'happy-dom'
import { afterEach, beforeEach, expect, test } from 'bun:test'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import AuditLogPage from '../src/pages/audit-log'
import LoadingSkeleton from '../src/components/loading-skeleton'

let browser: Window
let root: Root
let container: HTMLDivElement

beforeEach(() => {
  browser = new Window({ url: 'https://dashboard.keysy.net' })
  Object.assign(globalThis, { window: browser, document: browser.document, IS_REACT_ACT_ENVIRONMENT: true })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(() => root.unmount())
  await browser.happyDOM.close()
})

test('Audit log shows the empty table and search', async () => {
  await act(() => root.render(<AuditLogPage />))
  expect(container.querySelector('h1')?.textContent).toBe('Audit log')
  const search = container.querySelector<HTMLInputElement>('input[aria-label="Search audit log"]')
  expect(search?.placeholder).toBe('Search audit log')
  expect([...container.querySelectorAll('thead th')].map((header) => [header.textContent, header.getAttribute('scope')])).toEqual([
    ['Time', 'col'], ['Actor', 'col'], ['Action', 'col'], ['Details', 'col'],
  ])
  expect(container.querySelector('tbody')?.textContent).toBe('No records yet.')
  expect(container.querySelector('nav, button')).toBeNull()
})

test('Audit log skeleton shows four columns', async () => {
  await act(() => root.render(<LoadingSkeleton pathname="/audit-log" />))
  const search = container.querySelector<HTMLElement>('.skeleton-audit-search')!
  expect([search.style.width, search.style.height]).toEqual(['624px', '32px'])
  const header = container.querySelector('.skeleton-table-header')!
  expect(header.children).toHaveLength(4)
  expect(header.getAttribute('style')).toContain('minmax(0, 140fr) minmax(0, 244fr) minmax(0, 240fr) minmax(0, 454fr)')
  expect([...container.querySelectorAll('.skeleton-table-row')].map((row) => row.children.length)).toEqual([4, 4, 4, 4, 4, 4])
})
