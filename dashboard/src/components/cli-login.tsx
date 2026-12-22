import { CircleAlert, X } from 'lucide-react'
import { useContext, useEffect, useState, type ReactNode } from 'react'
import { authorizeCLI, saveCLILogin, validChallenge } from '../lib/cli-login'
import AuthFooter from './auth-footer'
import Button from './button'
import { CurrentUserContext } from './current-user'
import KeysySymbol from './keysy-symbol'
import SignInCard from './sign-in-card'

// Matches the code lifetime in the API. A duration works even when this device's clock is wrong.
const codeLifetimeMs = 10 * 60 * 1000

function Card({ icon, title, description, children }: { icon?: ReactNode; title: string; description: ReactNode; children?: ReactNode }) {
  return (
    <main className="auth-page" aria-labelledby="cli-login-title">
      <section className="sign-in-card">
        {icon ? <span className="account-deleted-badge">{icon}</span> : <KeysySymbol size={36} />}
        <div className="sign-in-copy">
          <h1 id="cli-login-title">{title}</h1>
          <p>{description}</p>
        </div>
        {children}
      </section>
      <AuthFooter />
    </main>
  )
}

const alertIcon = <CircleAlert size={20} strokeWidth={2} aria-hidden />

export default function CLILogin({ challenge }: { challenge: string }) {
  const currentUser = useContext(CurrentUserContext)
  const [status, setStatus] = useState<'idle' | 'pending' | 'error' | 'cancelled' | 'used' | 'expired'>('idle')
  const [code, setCode] = useState('')
  const [copyStatus, setCopyStatus] = useState<'idle' | 'copied' | 'error'>('idle')

  useEffect(() => {
    if (!code) return
    const timer = setTimeout(() => setStatus('expired'), codeLifetimeMs)
    return () => clearTimeout(timer)
  }, [code])

  async function authorize() {
    setStatus('pending')
    try {
      const result = await authorizeCLI(challenge)
      if (result === 'signed-out') { setStatus('idle'); currentUser?.onSignedOut(); return }
      if (result === 'used') { setStatus('used'); return }
      setCode(result.code)
      setStatus('idle')
    } catch { setStatus('error') }
  }

  async function copyCode() {
    try {
      await window.navigator.clipboard.writeText(code)
      setCopyStatus('copied')
    } catch { setCopyStatus('error') }
  }

  const runAgain = <>Run <code>keysy login</code> again.</>
  if (!validChallenge(challenge)) return <Card icon={alertIcon} title="Invalid sign-in link" description={runAgain} />
  if (!currentUser) return <SignInCard description="to continue to Keysy CLI" onContinue={() => saveCLILogin(challenge)} />
  if (status === 'cancelled') return <Card icon={<X size={20} strokeWidth={2} aria-hidden />} title="Sign-in cancelled" description="Keysy CLI was not signed in. You can close this tab." />
  if (status === 'used') return <Card icon={alertIcon} title="Sign-in link already used" description={runAgain} />
  if (status === 'expired') return <Card icon={alertIcon} title="Code expired" description={runAgain} />

  const signedInAs = <p className="sign-in-terms">Signed in as {currentUser.user.email}</p>
  if (code) {
    return (
      <Card title="Paste this code in your terminal" description="Keysy CLI finishes signing in once you paste it.">
        <code className="cli-login-code">{code}</code>
        <div className="cancel-deletion-actions">
          <Button variant="primary" onClick={() => void copyCode()}>{copyStatus === 'copied' ? 'Copied' : 'Copy code'}</Button>
        </div>
        <span className="visually-hidden" role="status">{copyStatus === 'copied' ? 'Code copied.' : ''}</span>
        {copyStatus === 'error' && <p className="cancel-deletion-error" role="alert">Could not copy. Select the code and copy it.</p>}
        {signedInAs}
      </Card>
    )
  }

  const pending = status === 'pending'
  return (
    <Card title="Authorize Keysy CLI" description={<>Keysy CLI is asking to sign in to your account.<br />Continue only if you ran <code>keysy login</code>.</>}>
      {status === 'error' && <p className="cancel-deletion-error" role="alert">Could not authorize Keysy CLI. Try again.</p>}
      <div className="cancel-deletion-actions">
        <Button disabled={pending} onClick={() => setStatus('cancelled')}>Cancel</Button>
        <Button variant="primary" disabled={pending} onClick={() => void authorize()}>Authorize</Button>
      </div>
      {signedInAs}
    </Card>
  )
}
