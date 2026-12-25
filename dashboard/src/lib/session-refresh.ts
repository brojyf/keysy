import { SaveRequestError } from './save-request-error'

let pendingRefresh: Promise<Response> | null = null
let logoutPending = false
let sessionVersion = 0
const requestTimeoutMilliseconds = 20_000

function requestSignal(source?: AbortSignal | null) {
  const timeout = AbortSignal.timeout(requestTimeoutMilliseconds)
  return source ? AbortSignal.any([source, timeout]) : timeout
}

// https://bugs.webkit.org/show_bug.cgi?id=193533
function fetchWithTimeout(url: string, init: RequestInit): Promise<Response> {
  return fetch(url, { ...init, cache: 'no-store', signal: requestSignal(init.signal) })
}

function refreshSession(authURL: string): Promise<Response> {
  pendingRefresh ??= fetchWithTimeout(new URL('/v0/auth/refresh', authURL).href, { method: 'POST', credentials: 'include' }).finally(() => {
    pendingRefresh = null
  })
  return pendingRefresh
}

export async function logoutSession(authURL: string): Promise<Response> {
  logoutPending = true
  sessionVersion += 1
  try {
    await pendingRefresh?.catch(() => {})
    return await fetchWithTimeout(new URL('/v0/auth/logout', authURL).href, { method: 'POST', credentials: 'include' })
  } finally {
    logoutPending = false
  }
}

export async function fetchWithSessionRefresh(url: string, authURL: string, init: RequestInit = {}): Promise<Response> {
  const requestVersion = sessionVersion
  const response = await fetchWithTimeout(url, { ...init, credentials: 'include' })
  if (response.status !== 401) return response
  if (logoutPending || requestVersion !== sessionVersion) throw new Error('Session changed')
  const refresh = await refreshSession(authURL)
  if (logoutPending || requestVersion !== sessionVersion) throw new Error('Session changed')
  if (refresh.status === 401) return response
  if (!refresh.ok) throw new SaveRequestError(refresh)
  return fetchWithTimeout(url, { ...init, credentials: 'include' })
}
