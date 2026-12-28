import { Link } from '@tanstack/react-router'
import { Folder, KeyRound } from 'lucide-react'
import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { TableSearch } from './account-table-controls'
import { organizationPath } from '../lib/organization-route'
import { providerIcon } from '../lib/provider-icons'
import { searchSecrets } from '../lib/secret-search'
import type { SecretFolder } from '../lib/secret-queries'
import './folder-search.css'

export default function FolderSearch({ folders, organizationID, children }: { folders: SecretFolder[]; organizationID: string; children: ReactNode }) {
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const listId = useId()
  const links = useRef<(HTMLAnchorElement | null)[]>([])
  const searching = !!query.trim()
  const results = searchSecrets(folders, query)
  const selected = Math.min(active, results.length - 1)

  function change(value: string) {
    setQuery(value)
    setActive(0)
  }

  function keyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Escape') { change(''); return }
    if (!searching) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!results.length) return
      const next = Math.max(0, Math.min(results.length - 1, selected + (event.key === 'ArrowDown' ? 1 : -1)))
      setActive(next)
      links.current[next]?.scrollIntoView?.({ block: 'nearest' })
    } else if (event.key === 'Enter' && selected >= 0) {
      event.preventDefault()
      links.current[selected]?.click()
    }
  }

  return (
    <>
      <div className="folder-search"><TableSearch label="Search folders and keys" value={query} onChange={change} inputProps={{
        role: 'combobox', 'aria-expanded': searching, 'aria-controls': searching ? listId : undefined,
        'aria-activedescendant': searching && selected >= 0 ? `${listId}-${selected}` : undefined,
        'aria-autocomplete': 'list', onKeyDown: keyDown,
      }} /></div>
      {searching ? (
        <div className="folder-search-results">
          <ul id={listId} role="listbox" aria-label="Search results">
            {results.map((result, index) => {
              const icon = result.type === 'key' ? providerIcon(result.name) : null
              return (
                <li id={`${listId}-${index}`} role="option" aria-selected={index === selected} key={`${result.type}:${result.path}:${result.name}`}>
                  <Link ref={(element) => { links.current[index] = element }} className="folder-search-result" tabIndex={-1} to={organizationPath(organizationID, `/secrets/${result.path}`)}>
                    {result.type === 'folder' ? <Folder size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden /> : icon
                      ? <svg width={16} height={16} viewBox={icon.viewBox} fill={icon.color} aria-hidden><path d={icon.path} /></svg>
                      : <KeyRound size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />}
                    <span className="folder-search-text"><span className="folder-search-name" title={result.name}>{result.name}</span>{result.parent && <span className="folder-search-path" title={result.parent}><bdi dir="ltr">{result.parent}</bdi></span>}</span>
                  </Link>
                </li>
              )
            })}
          </ul>
          {!results.length && <p className="folder-search-empty" role="status">No folders or keys found</p>}
        </div>
      ) : children}
    </>
  )
}
