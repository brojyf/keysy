import { Search, X } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { isValidSearchText, maxQueryLength, parseFilter, searchSuggestions, type AuditFilter, type SearchSuggestion } from '../lib/audit-log-search'

// Free text searches after typing pauses this long (Algolia recommends 200 ms; DataTables waits 400 ms for server-side search).
export const SEARCH_DEBOUNCE_MS = 300
const listboxID = 'audit-log-suggestions'

type AuditLogSearchProps = {
  filters: AuditFilter[]
  q: string
  onSearch: (filters: AuditFilter[], q: string) => void
}

// Figma Audit log › Search focus, Typing time:, and Query views. Prefixed text becomes a chip on Enter or a picked suggestion.
export default function AuditLogSearch({ filters, q, onSearch }: AuditLogSearchProps) {
  const input = useRef<HTMLInputElement>(null)
  const debounce = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [text, setText] = useState(q)
  const [invalid, setInvalid] = useState(false)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  // The date range suggestion starts this month and ends today.
  const [today] = useState(() => new Date())
  const suggestions = open ? searchSuggestions(text, today) : []
  const valueColumn = suggestions.some(({ kind }) => kind !== 'key')

  useEffect(() => () => clearTimeout(debounce.current), [])

  function search(nextFilters: AuditFilter[], nextQ: string) {
    clearTimeout(debounce.current)
    onSearch(nextFilters, nextQ)
  }

  // The free text that the input would search. Prefixed text waits for Enter, so a half-typed chip never searches.
  function typedQ(value: string) {
    const freeText = value.trim()
    return parseFilter(value, new Date()) === null && (freeText === '' || isValidSearchText(freeText, maxQueryLength)) ? freeText : q
  }

  function changeText(value: string) {
    setText(value)
    // Too-long free text shows Invalid at once; prefixed text is checked on Enter.
    const freeText = value.trim()
    setInvalid(parseFilter(value, new Date()) === null && freeText !== '' && !isValidSearchText(freeText, maxQueryLength))
    setActive(-1)
    setOpen(true)
    clearTimeout(debounce.current)
    const nextQ = typedQ(value)
    if (nextQ !== q) debounce.current = setTimeout(() => onSearch(filters, nextQ), SEARCH_DEBOUNCE_MS)
  }

  function commit(value: string) {
    const filter = parseFilter(value, new Date())
    const freeText = value.trim()
    if (filter === 'invalid' || (filter === null && freeText !== '' && !isValidSearchText(freeText, maxQueryLength))) {
      clearTimeout(debounce.current)
      setInvalid(true)
      return
    }
    setActive(-1)
    setOpen(false)
    if (filter) {
      setText('')
      search([...filters.filter(({ key }) => key !== filter.key), filter], '')
    } else {
      search(filters, freeText)
    }
  }

  function choose(suggestion: SearchSuggestion) {
    if (suggestion.kind === 'value') {
      commit(suggestion.text)
      return
    }
    setText(suggestion.text)
    setInvalid(false)
    setActive(-1)
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      setOpen(true)
      const count = searchSuggestions(text, today).length
      if (count) setActive((index) => event.key === 'ArrowDown' ? (index + 1) % count : (index <= 0 ? count : index) - 1)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      if (suggestions[active]) choose(suggestions[active])
      else commit(text)
    } else if (event.key === 'Escape' && open) {
      setOpen(false)
      setActive(-1)
    } else if (event.key === 'Backspace' && text === '' && filters.length) {
      search(filters.slice(0, -1), typedQ(text))
    }
  }

  function clear() {
    setText('')
    setInvalid(false)
    search([], '')
    input.current?.focus()
  }

  return (
    <div className="audit-log-search-field">
      <div className={`account-search audit-log-search${invalid ? ' audit-log-search-invalid' : ''}`}>
        <Search size={14} strokeWidth={1.17} absoluteStrokeWidth aria-hidden />
        {filters.map(({ key, value }) => (
          <span key={key} className="audit-log-chip">
            <span className="audit-log-chip-key">{key}:</span>
            {value}
            <button type="button" aria-label={`Remove ${key}:${value}`} onClick={() => { search(filters.filter((filter) => filter.key !== key), typedQ(text)); input.current?.focus() }}>
              <X size={12} strokeWidth={2} absoluteStrokeWidth aria-hidden />
            </button>
          </span>
        ))}
        <input
          ref={input}
          role="combobox"
          aria-label="Search audit log"
          aria-autocomplete="list"
          aria-expanded={suggestions.length > 0}
          aria-controls={listboxID}
          aria-activedescendant={suggestions[active] ? `${listboxID}-${active}` : undefined}
          aria-invalid={invalid || undefined}
          aria-describedby={invalid ? 'audit-log-search-error' : undefined}
          autoComplete="off"
          spellCheck={false}
          placeholder={filters.length ? undefined : 'Search audit log'}
          value={text}
          onInput={(event) => changeText(event.currentTarget.value)}
          onKeyDown={onKeyDown}
          onFocus={() => setOpen(true)}
          onBlur={() => { setOpen(false); setActive(-1) }}
        />
        {invalid && <span className="audit-log-search-error" aria-hidden="true">Invalid</span>}
        <span id="audit-log-search-error" className="visually-hidden" role="status">{invalid ? 'Use a valid filter value.' : ''}</span>
        {(text || filters.length > 0) && (
          <button type="button" aria-label="Clear search" onClick={clear}>
            <X size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden />
          </button>
        )}
      </div>
      {suggestions.length > 0 && (
        <ul id={listboxID} role="listbox" aria-label="Search suggestions" className={`audit-log-suggestions${valueColumn ? ' audit-log-suggestions-values' : ''}`}>
          {suggestions.map((suggestion, index) => (
            <li
              key={suggestion.text}
              id={`${listboxID}-${index}`}
              role="option"
              aria-selected={index === active}
              // Keep focus in the input while picking with the pointer.
              onMouseDown={(event) => event.preventDefault()}
              onMouseEnter={() => setActive(index)}
              onClick={() => choose(suggestion)}
            >
              <span className="audit-log-suggestion-text">{suggestion.text}</span>
              <span className="audit-log-suggestion-description">{suggestion.description}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
