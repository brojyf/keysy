import { Search, X } from 'lucide-react'
import { useRef, type ComponentProps } from 'react'

export function TableSearch({ label, value, onChange, inputProps, onClear }: { label: string; value: string; onChange: (value: string) => void; inputProps?: ComponentProps<'input'>; onClear?: () => void }) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <div className="account-search">
      <Search size={14} strokeWidth={1.17} absoluteStrokeWidth aria-hidden />
      <input {...inputProps} ref={input} value={value} placeholder={label} aria-label={label} onInput={(event) => onChange(event.currentTarget.value)} />
      {value && (
        <button type="button" aria-label="Clear search" onClick={() => { onClear?.(); onChange(''); input.current?.focus() }}>
          <X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden />
        </button>
      )}
    </div>
  )
}

export function SortableHeader({ label, direction, onToggle, active = true }: { label: string; direction: 'ascending' | 'descending'; onToggle: () => void; active?: boolean }) {
  return (
    <th aria-sort={active ? direction : undefined}>
      <button className="account-sort" type="button" onClick={onToggle} data-direction={active ? undefined : direction}>
        {label}
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden>
          <path d="M17 10L12 5L7 10M12 5V19" />
        </svg>
      </button>
    </th>
  )
}

export function MoreIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor" aria-hidden>
      <circle cx="3.33" cy="8" r="1.33" />
      <circle cx="8" cy="8" r="1.33" />
      <circle cx="12.67" cy="8" r="1.33" />
    </svg>
  )
}
