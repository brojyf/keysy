import { useLocation, useNavigate, Link } from '@tanstack/react-router'
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { QueryClient, QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from '../lib/api-client'
import { logoutSession } from '../lib/session-refresh'
import { parseSessionUser, type SessionUser } from '../lib/session-user'
import { organizationForPath, organizationPath, organizationRoute } from '../lib/organization-route'
import { readRecentOrganizationIDs, recentOrganizations, rememberOrganization } from '../lib/recent-organizations'
import { organizationQueryOptions, useOrganizationMutations } from '../lib/organization-queries'
import { serviceURLs } from '../lib/service-urls'
import { CurrentUserContext } from './current-user'
import Rail from './rail'
import SignOutDialog from './sign-out-dialog'
import InvitationLinkDialog from './invitation-link-dialog'
import { openDialog } from '../lib/dialog-controls'
import Topbar from './topbar'
import LoadingSkeleton from './loading-skeleton'
import KeysySymbol from './keysy-symbol'
import CancelDeletion from './cancel-deletion'
import AgentPanel from './agent-panel'

function SessionGateContent({ children }: { children: ReactNode }) {
  const { authURL } = serviceURLs()
  const pathname = useLocation({ select: (location) => location.pathname })
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [user, setUser] = useState<SessionUser | null>()
  const [sessionError, setSessionError] = useState(false)
  const [logoutStatus, setLogoutStatus] = useState<'idle' | 'pending' | 'error'>('idle')
  const [sessionCheck, setSessionCheck] = useState(0)
  const [agentOpen, setAgentOpen] = useState(false)
  const signOutDialog = useRef<HTMLDialogElement>(null)
  const [currentSession, setCurrentSession] = useState<AbortController>()
  const navigation = useRef({ pathname })
  useLayoutEffect(() => { navigation.current = { pathname } }, [pathname])

  const signedOut = useCallback((controller: AbortController | undefined) => {
    if (!controller || controller.signal.aborted) return
    controller.abort()
    queryClient.clear()
    setUser(null)
  }, [queryClient])

  useEffect(() => {
    const controller = new AbortController()
    async function checkSession() {
      try {
        const response = await apiFetch('/v0/me', { signal: controller.signal })
        if (response.status === 401) {
          if (!controller.signal.aborted) setUser(null)
          return
        }
        if (!response.ok) throw new Error('Session check failed')
        const session = parseSessionUser(await response.json())
        // A user with a scheduled deletion sees only the cancel deletion page, which needs no orgs.
        if (!session.purgeAt) await queryClient.query(organizationQueryOptions(session.id, controller.signal, () => signedOut(controller)))
        if (!controller.signal.aborted) { setCurrentSession(controller); setUser(session) }
      } catch {
        // Only a 401 means signed out; any other failure must not show sign-in.
        if (!controller.signal.aborted) setSessionError(true)
      }
    }
    void checkSession()
    return () => { controller.abort(); queryClient.clear() }
  }, [authURL, sessionCheck, queryClient, signedOut])

  const onSignedOut = () => signedOut(currentSession)
  const organizationQuery = useQuery({ ...organizationQueryOptions(user?.id ?? '', currentSession?.signal, onSignedOut), enabled: !!user && !user.purgeAt })
  const organizations = organizationQuery.data ?? []
  const { createOrganization: addOrganization, renameOrganization, deleteOrganization: removeOrganization, leaveOrganization: exitOrganization } = useOrganizationMutations(user?.id ?? '', currentSession?.signal, onSignedOut)

  async function createOrganization(name: string) {
    const startedAt = navigation.current
    const organization = await addOrganization(name)
    if (organization && currentSession && !currentSession.signal.aborted && navigation.current === startedAt) {
      void navigate({ to: organizationPath(organization.id, '/secrets') })
    }
    return organization
  }

  const deleteOrganization = (organizationID: string) => leaveCurrentOrganization(organizationID, removeOrganization)
  const leaveOrganization = (organizationID: string) => leaveCurrentOrganization(organizationID, exitOrganization)

  // After a deletion or a leave, move to the most recent remaining organization.
  async function leaveCurrentOrganization(organizationID: string, remove: typeof removeOrganization) {
    const startedAt = navigation.current
    const result = await remove(organizationID)
    if (result && currentSession && !currentSession.signal.aborted && navigation.current === startedAt && !result.organizations.some((item) => item.id === organizationID)) {
      const next = recentOrganizations(result.organizations, readRecentOrganizationIDs(user!.id))[0]
      void navigate({ to: next ? organizationPath(next.id, '/secrets') : '/account/organizations', replace: true })
    }
    return result
  }

  const route = user ? organizationRoute(organizations.length, pathname) : null
  const preferredOrganization = user ? recentOrganizations(organizations, readRecentOrganizationIDs(user.id))[0] : undefined
  const organization = organizationForPath(organizations, pathname, preferredOrganization)
  const organizationScoped = pathname === '/orgs' || pathname.startsWith('/orgs/')
  const signedOutPage = pathname === '/signin' || pathname === '/account-deleted'
  let redirect: string | null = null
  // Legacy entries keep their query string and hash on the way to the organization page.
  let keepSuffix = false
  if (user === null && !signedOutPage) redirect = '/signin'
  else if (user?.purgeAt) redirect = null
  else if (user && signedOutPage) redirect = preferredOrganization ? organizationPath(preferredOrganization.id, '/secrets') : '/account/organizations'
  else if (user && /^\/(secrets|services|people|audit-log|settings)(?:\/|$)/.test(pathname)) {
    redirect = preferredOrganization ? organizationPath(preferredOrganization.id, pathname) : '/account/organizations'
    keepSuffix = !!preferredOrganization
  }
  else if (route === '/account/organizations' && !organizationScoped) redirect = route
  const userID = user?.id
  const organizationID = organization?.id
  useEffect(() => {
    if (userID && organizationScoped && organizationID && organizationQuery.data) rememberOrganization(userID, organizationID, organizationQuery.data)
  }, [userID, organizationScoped, organizationID, organizationQuery.data])
  useEffect(() => {
    if (redirect) void navigate({ to: redirect, replace: true, ...(keepSuffix && { search: true, hash: true }) })
  }, [redirect, keepSuffix, navigate])

  function retrySessionCheck() {
    setSessionError(false)
    setUser(undefined)
    setSessionCheck((count) => count + 1)
  }

  function deletionCancelled() {
    void navigate({ to: '/account', replace: true })
    retrySessionCheck()
  }

  function requestSignOut() {
    if (logoutStatus === 'error') setLogoutStatus('idle')
    const dialog = signOutDialog.current
    if (!dialog) return
    openDialog(dialog)
  }

  async function logout() {
    if (logoutStatus === 'pending') return
    setLogoutStatus('pending')
    try {
      const response = await logoutSession(authURL)
      if (!response.ok) throw new Error('Logout failed')
      signedOut(currentSession)
      setSessionError(false)
      setLogoutStatus('idle')
    } catch {
      setLogoutStatus('error')
    }
  }

  if (sessionError) {
    return (
      <main className="auth-page" aria-labelledby="session-error-title">
        <section className="sign-in-card">
          <KeysySymbol size={36} />
          <div className="sign-in-copy">
            <h1 id="session-error-title">Can't reach Keysy</h1>
            <p role="alert">Your session could not be checked. Try again in a moment.</p>
          </div>
          <button type="button" className="auth-button" onClick={retrySessionCheck}>Try again</button>
        </section>
      </main>
    )
  }

  if (user === undefined || redirect) {
    return <LoadingSkeleton pathname={pathname} />
  }

  if (user?.purgeAt) {
    // A failed logout after a deletion can leave a valid access cookie; the deleted page still shows.
    if (pathname === '/account-deleted') return children
    return <CancelDeletion purgeAt={user.purgeAt} signOutStatus={logoutStatus} onSignOut={() => void logout()} onCancelled={deletionCancelled} onSignedOut={onSignedOut} />
  }

  if (user) {
    const accountMenu = { displayName: user.displayName, avatarUrl: user.avatarUrl, email: user.email, onSignOutRequest: requestSignOut }
    return (
      <CurrentUserContext.Provider value={{
        user,
        organizations,
        organization,
        createOrganization,
        renameOrganization,
        deleteOrganization,
        leaveOrganization,
        onUserChange: (updated) => setUser((current) => current ? updated : current),
        onSignedOut,
        onSignOutRequest: requestSignOut,
      }}>
        <div className="dashboard">
          <Topbar agentOpen={agentOpen} onAgentToggle={() => setAgentOpen((open) => !open)} />
          <div className="dashboard-body">
            {route === 'full' && organization && <Rail {...accountMenu} />}
            <main className="dashboard-content">
              {organizationScoped && !organization ? (
                <section aria-labelledby="organization-unavailable-title">
                  <h1 id="organization-unavailable-title">Organization unavailable</h1>
                  <p>This organization does not exist, was deleted, or you no longer have access.</p>
                  <Link to="/account/organizations">View your organizations</Link>
                </section>
              ) : children}
            </main>
            {organization && <AgentPanel open={agentOpen} />}
          </div>
        </div>
        <InvitationLinkDialog />
        <SignOutDialog ref={signOutDialog} status={logoutStatus} onConfirm={logout} />
      </CurrentUserContext.Provider>
    )
  }

  return children
}

export default function SessionGate({ children }: { children: ReactNode }) {
  const [queryClient] = useState(() => new QueryClient())
  return <QueryClientProvider client={queryClient}><SessionGateContent>{children}</SessionGateContent></QueryClientProvider>
}
