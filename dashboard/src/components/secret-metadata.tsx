import { formatExpiry } from '../lib/secret-expiry'

export function NoteInput({ name, value, disabled, autoFocus, onChange, onBlur, onCancel }: { name: string; value: string; disabled: boolean; autoFocus?: boolean; onChange: (value: string) => void; onBlur?: () => void; onCancel?: () => void }) {
  return <input className="secret-input secret-note-input" aria-label={`Note of ${name}`} placeholder="Note" maxLength={60} autoComplete="off" autoFocus={autoFocus} value={value} disabled={disabled}
    onInput={(event) => onChange(event.currentTarget.value)} onBlur={onBlur}
    onKeyDown={(event) => { if (event.key === 'Escape' && onCancel) { event.preventDefault(); event.stopPropagation(); onCancel() } }} />
}

export function NoteToggle({ name, value, disabled, onClick }: { name: string; value: string; disabled: boolean; onClick: () => void }) {
  return <button className="secret-note-toggle" type="button" aria-label={`Edit note of ${name}`} title={value || undefined} disabled={disabled} onClick={onClick}>{value || '—'}</button>
}

export function Expiry({ expiresOn }: { expiresOn: string | undefined }) {
  if (!expiresOn) return <span className="secret-expiry-empty">—</span>
  const { label, urgent } = formatExpiry(expiresOn)
  return <time className={urgent ? 'secret-expiry-urgent' : undefined} dateTime={expiresOn}>{label}</time>
}
