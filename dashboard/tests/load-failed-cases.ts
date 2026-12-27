import { expect, mock, test } from 'bun:test'
import { act } from 'react'

const requestID = '7f3c9a2e-41b8-4d0e-9c5a-2b6e8f1d0a37'

export const serverError = (headers: Record<string, string> = { 'X-Request-ID': requestID }) => () => Promise.resolve(new Response(null, { status: 500, headers }))

type LoadFailedCase = {
  heading: string
  container: () => HTMLElement
  load: (respond: () => Promise<Response>) => Promise<void>
  recover: () => void
  expectContent: () => void
}

const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)) })

export function testLoadFailed(page: string, { heading, container, load, recover, expectContent }: LoadFailedCase) {
  const alert = () => container().querySelector('[role="alert"]')!
  const copyButton = () => alert().querySelector<HTMLButtonElement>('.load-failed-request-id button')!
  const tryAgain = () => [...alert().querySelectorAll('button')].find((button) => button.textContent === 'Try again')!
  const clickCopy = () => act(async () => { copyButton().click() })
  const stubClipboard = (writeText: (text: string) => Promise<void>) => Object.defineProperty(window.navigator, 'clipboard', { configurable: true, value: { writeText } })

  test(`${page}: a server error shows its request ID and copies it`, async () => {
    await load(serverError())
    expect(alert().querySelector('h2')?.textContent).toBe(heading)
    expect(alert().querySelector('.load-failed-request-id span')?.textContent).toBe('Request ID')
    expect(alert().querySelector('.load-failed-request-id code')?.textContent).toBe(requestID)
    expect(copyButton().getAttribute('aria-label')).toBe('Copy request ID')
    const writeText = mock((_text: string) => Promise.resolve())
    stubClipboard(writeText)
    await clickCopy()
    expect(writeText).toHaveBeenCalledWith(requestID)
    expect(copyButton().getAttribute('aria-label')).toBe('Request ID copied')
    expect(copyButton().querySelector('.lucide-check')).not.toBeNull()
    expect(alert().querySelector('[role="status"]')?.textContent).toBe('Request ID copied.')
    stubClipboard(() => Promise.reject(new Error('denied')))
    await clickCopy()
    expect(copyButton().getAttribute('aria-label')).toBe('Copy failed. Try again.')
    expect(copyButton().querySelector('.lucide-copy')).not.toBeNull()
    expect(alert().querySelector('[role="status"]')?.textContent).toBe('Could not copy. Try again.')
  })

  test(`${page}: a server error without a request ID shows no Request ID row`, async () => {
    await load(serverError({}))
    expect(alert().querySelector('h2')?.textContent).toBe(heading)
    expect(alert().textContent).not.toContain('Request ID')
  })

  test(`${page}: a request with no response says Keysy is unreachable`, async () => {
    await load(() => Promise.reject(new TypeError('Failed to fetch')))
    expect(alert().querySelector('h2')?.textContent).toBe("Couldn't reach Keysy")
    expect(alert().textContent).not.toContain('Request ID')
  })

  test(`${page}: Try again loads the content`, async () => {
    await load(serverError())
    recover()
    await act(async () => { tryAgain().click() })
    await settle()
    expect(container().querySelector('.load-failed')).toBeNull()
    expectContent()
  })
}
