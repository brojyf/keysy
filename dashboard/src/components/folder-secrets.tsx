import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Check, Copy, KeyRound } from 'lucide-react'
import { Fragment, useEffect, useId, useRef, useState } from 'react'
import { useCurrentUser } from './current-user'
import IconButton from './icon-button'
import { SecretTableSkeleton } from './loading-skeleton'
import { pathAndAncestors } from '../lib/folder-tree'
import { organizationPath } from '../lib/organization-route'
import { readSecretValue, secretFolderQueryOptions } from '../lib/secret-queries'
import './folder-secrets.css'

type Reading = { key: string; status: 'loading' | 'failed' } | { key: string; status: 'shown'; value: string }

export default function FolderSecrets({ folder }: { folder: string }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const organizationID = organization?.id ?? ''
  const folderQuery = useQuery({ ...secretFolderQueryOptions(user.id, organizationID, organization?.role, onSignedOut), enabled: !!organization })
  if (folderQuery.isError) return null
  const keys = folderQuery.data?.find((item) => item.folder === folder)?.keys
  const hasSubfolders = folderQuery.data?.some((item) => item.folder.startsWith(`${folder}/`))
  const paths = pathAndAncestors(folder)
  return (
    <div className="account-page folder-secrets">
      <header className="account-page-header">
        <KeyRound size={18} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
        {paths.map((path, i) => {
          const name = path.slice(path.lastIndexOf('/') + 1)
          return (
            <Fragment key={path}>
              <span className="account-page-slash" aria-hidden>/</span>
              {i === paths.length - 1 ? <h1>{name}</h1> : <Link className="folder-secrets-parent" to={organizationPath(organizationID, `/secrets/${path}`)}>{name}</Link>}
            </Fragment>
          )
        })}
      </header>
      {folderQuery.isPending
        ? <SecretTableSkeleton />
        : keys
          ? <SecretTable key={`${organizationID}/${folder}`} folder={folder} keys={keys} />
          : <p className="folder-secrets-message">{hasSubfolders ? 'This folder has only subfolders. Open one to see its secrets.' : 'This folder does not exist or has no secrets.'}</p>}
    </div>
  )
}

function SecretTable({ folder, keys }: { folder: string; keys: string[] }) {
  const { user, organization, onSignedOut } = useCurrentUser()
  const queryClient = useQueryClient()
  const request = useRef<AbortController>(null)
  const [reading, setReading] = useState<Reading | null>(null)
  useEffect(() => () => request.current?.abort(), [])

  async function toggle(key: string) {
    request.current?.abort()
    if (reading?.key === key && reading.status !== 'failed') { setReading(null); return }
    const { signal } = request.current = new AbortController()
    setReading({ key, status: 'loading' })
    const result = await readSecretValue(organization!.id, folder, key, signal).catch(() => 'failed' as const)
    if (signal.aborted) return
    if (result === 'signed-out') { onSignedOut(); return }
    if (result === 'unavailable') void queryClient.invalidateQueries({ queryKey: ['secret-folders', user.id, organization!.id] })
    setReading(typeof result === 'object' ? { key, status: 'shown', value: result.value } : { key, status: 'failed' })
  }

  return (
    <div className="account-table secret-table">
      <table>
        <thead><tr><th>Key</th><th>Value</th></tr></thead>
        <tbody>
          {keys.map((key) => (
            <tr key={key}>
              <td className="secret-key">{key}</td>
              <td><SecretValue name={key} reading={reading?.key === key ? reading : null} onToggle={() => void toggle(key)} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function SecretValue({ name, reading, onToggle }: { name: string; reading: Reading | null; onToggle: () => void }) {
  const id = useId()
  const shown = reading?.status === 'shown'
  return (
    <div className="secret-value">
      <button className="secret-value-toggle" type="button" aria-label={`${shown ? 'Hide' : 'Show'} ${name}`} aria-describedby={shown ? id : undefined}
        aria-busy={reading?.status === 'loading' || undefined} onClick={onToggle}>
        {shown
          ? <code id={id}>{reading.value || <span className="secret-value-empty">Empty</span>}</code>
          : <span aria-hidden>••••••••••••</span>}
      </button>
      {shown && <CopyValue name={name} value={reading.value} />}
      {reading?.status === 'failed' && <span className="secret-value-error" role="alert">Could not show the value. Try again.</span>}
    </div>
  )
}

function CopyValue({ name, value }: { name: string; value: string }) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const label = status === 'copied' ? `${name} copied` : status === 'failed' ? 'Copy failed. Try again.' : `Copy ${name}`
  return (
    <>
      <IconButton shape="square" aria-label={label} title={label}
        onClick={() => void window.navigator.clipboard.writeText(value).then(() => setStatus('copied'), () => setStatus('failed'))}>
        {status === 'copied' ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
      </IconButton>
      <span className="visually-hidden" role="status">{status === 'idle' ? '' : label}</span>
    </>
  )
}
