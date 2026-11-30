import { useEffect, useId, useRef, useState } from 'react'
import { apiFetch } from '../lib/api-client'
import { closeDialog, openDialog } from '../lib/dialog-controls'
import { parseInvitation, type InboxInvitation } from '../lib/inbox-queries'
import { readInvitationLink, removeInvitationLink, writeInvitationLink } from '../lib/invitation-link'
import { SaveRequestError } from '../lib/save-request-error'
import { logoutSession } from '../lib/session-refresh'
import { serviceURLs } from '../lib/service-urls'
import Button from './button'
import { useCurrentUser } from './current-user'
import Dialog from './dialog'
import JoinInvitationDialog from './join-invitation-dialog'

const serverFailureMessage = "Keysy couldn't load this invitation. Try again in a moment."

export default function InvitationLinkDialog() {
  const { user, onSignedOut } = useCurrentUser()
  const onSignedOutRef = useRef(onSignedOut)
  useEffect(() => { onSignedOutRef.current = onSignedOut }, [onSignedOut])
  const invitationID = useRef<string | null | undefined>(undefined)
  const dialog = useRef<HTMLDialogElement>(null)
  const controller = useRef<AbortController | null>(null)
  const descriptionID = useId()
  const [result, setResult] = useState<InboxInvitation | 'wrong-account' | 'invalid' | 'load-failed' | null>(null)
  const [failure, setFailure] = useState({ message: '', requestId: null as string | null })
  const [status, setStatus] = useState<'idle' | 'pending' | 'error'>('idle')
  const signingOut = useRef(false)
  const retrying = useRef(false)

  async function load(id: string) {
    const current = new AbortController()
    controller.current = current
    let response: Response
    try {
      response = await apiFetch(`/v0/invitations/${encodeURIComponent(id)}`, { signal: current.signal })
    } catch (error) {
      if (!current.signal.aborted) {
        // A failed session refresh is a server error, so keep its request ID.
        setFailure(error instanceof SaveRequestError
          ? { message: serverFailureMessage, requestId: error.requestId }
          : { message: "Couldn't reach Keysy. Check your connection and try again.", requestId: null })
        setResult('load-failed')
      }
      return
    }
    if (current.signal.aborted) return
    if (response.status === 401) { writeInvitationLink(id); onSignedOutRef.current(); return }
    if (response.status === 400 || response.status === 404) { setResult('invalid'); return }
    try {
      if (response.status === 403) {
        const body = await response.json() as { error?: { code?: unknown } }
        if (current.signal.aborted) return
        if (body?.error?.code === 'INVITATION_ACCOUNT_MISMATCH') { setResult('wrong-account'); return }
      } else if (response.status === 200) {
        const invitation = parseInvitation(await response.json())
        if (!current.signal.aborted) setResult(invitation)
        return
      }
    } catch {
      // Invalid response bodies are server failures.
    }
    if (!current.signal.aborted) {
      setFailure({ message: serverFailureMessage, requestId: response.headers.get('X-Request-ID') })
      setResult('load-failed')
    }
  }

  useEffect(() => {
    if (invitationID.current === undefined) {
      invitationID.current = readInvitationLink()
      removeInvitationLink()
    }
    if (invitationID.current) void load(invitationID.current)
    return () => controller.current?.abort()
  }, [])

  function retry() {
    if (!dialog.current || dialog.current.hasAttribute('data-closing')) return
    retrying.current = true
    void closeDialog(dialog.current)
  }

  // Browsers fire close in a later task, so the retry waits for it; an earlier result would be cleared.
  function closeLoadFailure() {
    setResult(null)
    if (!retrying.current) return
    retrying.current = false
    if (invitationID.current && !controller.current?.signal.aborted) void load(invitationID.current)
  }

  useEffect(() => { if (result && dialog.current) openDialog(dialog.current) }, [result])

  async function signOut() {
    if (signingOut.current || !invitationID.current) return
    signingOut.current = true
    setStatus('pending')
    writeInvitationLink(invitationID.current)
    try {
      const response = await logoutSession(serviceURLs().authURL)
      if (!response.ok) throw new Error('Logout failed')
      onSignedOutRef.current()
    } catch {
      removeInvitationLink()
      setStatus('error')
    } finally { signingOut.current = false }
  }

  if (!result) return null
  if (typeof result !== 'string') return <JoinInvitationDialog dialogRef={dialog} invitation={result} onClose={() => setResult(null)} />
  if (result === 'load-failed') return <Dialog ref={dialog} title="Couldn't load invitation" describedBy={descriptionID} alert cancelLabel="Close" onClose={closeLoadFailure}
    action={<Button variant="primary" onClick={retry}>Retry</Button>}>
    <div className="save-failed-body">
      <p id={descriptionID}>{failure.message}</p>
      {failure.requestId && <div className="save-failed-request-id"><span>Request ID</span><code>{failure.requestId}</code></div>}
    </div>
  </Dialog>
  if (result === 'invalid') return <Dialog ref={dialog} title="Invalid invitation" describedBy={descriptionID} cancelLabel="Close" onClose={() => setResult(null)}>
    <p id={descriptionID}>This invitation is no longer valid. Ask the person who invited you to send a new one.</p>
  </Dialog>
  const pending = status === 'pending'
  return <Dialog ref={dialog} title="Wrong account" describedBy={descriptionID} closable={!pending} onClose={() => setResult(null)}
    action={<Button variant="danger" disabled={pending} onClick={signOut}>{pending ? 'Signing out...' : 'Sign out'}</Button>}>
    <p id={descriptionID}>You are signed in as {user.email}. Sign in with the email address that received this invitation.</p>
    {status === 'error' && <p className="dialog-error" role="alert">Could not sign out. Try again.</p>}
  </Dialog>
}
