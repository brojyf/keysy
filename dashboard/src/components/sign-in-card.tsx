import { serviceURLs } from '../lib/service-urls'
import AuthFooter from './auth-footer'
import KeysySymbol from './keysy-symbol'

export default function SignInCard({ description, onContinue }: { description?: string; onContinue?: () => void }) {
  const { authURL } = serviceURLs()
  return (
    <main className="auth-page" aria-labelledby="sign-in-title">
      <section className="sign-in-card">
        <KeysySymbol size={36} />
        <div className="sign-in-copy">
          <h1 id="sign-in-title">Sign in to Keysy</h1>
          {description && <p>{description}</p>}
        </div>
        <a className="auth-button" href={new URL('/v0/auth/google', authURL).href} onClick={onContinue}>
          <img src="/google-symbol.svg" width="18" height="18" alt="" />
          Continue with Google
        </a>
        <p className="sign-in-terms">
          By continuing, you agree to the{' '}
          <span>Terms</span> and{' '}
          <span>Privacy Policy</span>.
        </p>
      </section>
      <AuthFooter />
    </main>
  )
}
