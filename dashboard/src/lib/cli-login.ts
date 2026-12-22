import { apiFetch } from './api-client'

const key = 'keysy-cli-login'

// Google sign-in always returns to `/`, so the challenge waits here until then.
export function saveCLILogin(challenge: string) {
  try { window.sessionStorage.setItem(key, challenge) } catch { /* Storage may be unavailable. */ }
}

export function takeCLILogin() {
  try {
    const challenge = window.sessionStorage.getItem(key)
    window.sessionStorage.removeItem(key)
    return challenge
  } catch { return null }
}

// A PKCE S256 challenge: 32 bytes as unpadded base64url.
export function validChallenge(challenge: string) {
  return /^[\w-]{43}$/.test(challenge)
}

export async function authorizeCLI(challenge: string): Promise<{ code: string } | 'signed-out' | 'used'> {
  const response = await apiFetch('/v0/cli/authorize', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ codeChallenge: challenge }),
  })
  if (response.status === 401) return 'signed-out'
  if (response.status === 409) return 'used'
  if (response.status !== 201) throw new Error('CLI authorization failed')
  const { code } = await response.json() as { code?: unknown }
  if (typeof code !== 'string' || !code) throw new Error('Invalid CLI code')
  return { code }
}
