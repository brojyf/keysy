import { Link } from '@tanstack/react-router'
import { Folder } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

type FolderLinkProps = { to: string; name: string; current?: 'page' | 'location'; hasSubfolders: boolean; onReselect?: (link: Element) => void }

export default function FolderLink({ to, name, current, hasSubfolders, onReselect }: FolderLinkProps) {
  const label = useRef<HTMLSpanElement>(null)
  const [tooltip, setTooltip] = useState<{ top: number; left: number } | null>(null)

  function show() {
    const element = label.current
    if (!element || element.scrollWidth <= element.clientWidth) return
    const box = element.getBoundingClientRect()
    setTooltip({ top: box.top + box.height / 2, left: box.right })
  }
  const hide = () => setTooltip(null)

  useEffect(() => {
    if (!tooltip) return
    const dismiss = (event: Event) => { if (event.type === 'scroll' || (event as KeyboardEvent).key === 'Escape') setTooltip(null) }
    document.addEventListener('keydown', dismiss)
    document.addEventListener('scroll', dismiss, true)
    return () => {
      document.removeEventListener('keydown', dismiss)
      document.removeEventListener('scroll', dismiss, true)
    }
  }, [tooltip])

  return (
    <Link className="folder-link" to={to} activeOptions={{ exact: true }} aria-current={current}
      onPointerEnter={show} onPointerLeave={hide} onFocus={show} onBlur={hide}
      onClick={(event) => {
        hide()
        if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) onReselect?.(event.currentTarget)
      }}>
      <Folder size={14} strokeWidth={hasSubfolders ? 1.5 : 1} absoluteStrokeWidth aria-hidden />
      <span ref={label} className="folder-name">{name}</span>
      {tooltip && <span className="folder-tooltip" style={tooltip} aria-hidden>{name}</span>}
    </Link>
  )
}
