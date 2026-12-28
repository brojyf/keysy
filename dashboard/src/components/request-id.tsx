import { Check, Copy } from 'lucide-react'
import { useEffect, useState } from 'react'
import IconButton from './icon-button'
import './request-id.css'

export default function RequestID({ requestId }: { requestId: string }) {
  return <div className="request-id"><RequestIDText requestId={requestId} /></div>
}

export function CopyableRequestID({ requestId }: { requestId: string }) {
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
    <div className="request-id request-id-copyable">
      <RequestIDText requestId={requestId} />
      <IconButton shape="square" aria-label={label} title={label} onClick={() => void copy()}>
        {status === 'copied' ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
      </IconButton>
      <span className="visually-hidden" role="status">{status === 'copied' ? 'Request ID copied.' : status === 'failed' ? 'Could not copy. Try again.' : ''}</span>
    </div>
  )
}

function RequestIDText({ requestId }: { requestId: string }) {
  return <><span>Request ID</span><code>{requestId}</code></>
}
