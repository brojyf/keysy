import type { UseQueryResult } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { useEffect, useState } from 'react'
import { RequestError } from '../lib/request-error'
import Button from './button'
import IconButton from './icon-button'
import './dialog.css'
import './load-failed.css'

type LoadFailedProps = {
  things: string
  query: Pick<UseQueryResult, 'error' | 'isFetching' | 'refetch'>
}

export default function LoadFailed({ things, query }: LoadFailedProps) {
  const { error } = query
  const requestId = error instanceof RequestError ? error.requestId : null
  return (
    <div className="load-failed" role="alert">
      <h2>{error instanceof RequestError ? `Could not load ${things}` : "Couldn't reach Keysy"}</h2>
      <Button disabled={query.isFetching} onClick={() => void query.refetch()}>Try again</Button>
      {requestId && <RequestID key={requestId} requestId={requestId} />}
    </div>
  )
}

function RequestID({ requestId }: { requestId: string }) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  useEffect(() => {
    if (status !== 'copied') return
    const timer = setTimeout(() => setStatus('idle'), 2500)
    return () => clearTimeout(timer)
  }, [status])
  const label = status === 'copied' ? 'Request ID copied' : status === 'failed' ? 'Copy failed. Try again.' : 'Copy request ID'

  async function copy() {
    try {
      await window.navigator.clipboard.writeText(requestId)
      setStatus('copied')
    } catch {
      setStatus('failed')
    }
  }

  return (
    <div className="save-failed-request-id load-failed-request-id">
      <span>Request ID</span>
      <code>{requestId}</code>
      <IconButton shape="square" aria-label={label} title={label} onClick={() => void copy()}>
        {status === 'copied' ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
      </IconButton>
      <span className="visually-hidden" role="status">{status === 'copied' ? 'Request ID copied.' : status === 'failed' ? 'Could not copy. Try again.' : ''}</span>
    </div>
  )
}
