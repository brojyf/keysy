import type { UseQueryResult } from '@tanstack/react-query'
import { RequestError } from '../lib/request-error'
import Button from './button'
import { CopyableRequestID } from './request-id'
import './load-failed.css'

type LoadFailedProps = {
  things: string
  query: Pick<UseQueryResult, 'error' | 'isFetching' | 'refetch'>
}

export default function LoadFailed({ things, query }: LoadFailedProps) {
  const { error } = query
  const requestId = error instanceof RequestError ? error.requestId : null
  return (
    <div className="load-failed">
      <div role="alert"><h2>{error instanceof RequestError ? `Could not load ${things}` : "Couldn't reach Keysy"}</h2></div>
      <Button disabled={query.isFetching} onClick={() => void query.refetch()}>Try again</Button>
      {requestId && <CopyableRequestID key={requestId} requestId={requestId} />}
    </div>
  )
}
