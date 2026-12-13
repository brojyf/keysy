import { useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import './resizable-sidebar.css'

const minWidth = 180
const maxWidth = 400
const keyboardStep = 16
const storageKey = 'keysy-secrets-sidebar-width'

const clampWidth = (width: number) => Math.min(maxWidth, Math.max(minWidth, width))

function readWidth() {
  try {
    const width = Number(localStorage.getItem(storageKey))
    return width ? clampWidth(width) : null
  } catch {
    return null
  }
}

function saveWidth(width: number) {
  try {
    localStorage.setItem(storageKey, String(width))
  } catch {
    // Storage can be unavailable.
  }
}

// A second-column sidebar with a draggable right edge. Until the first resize it keeps the shared --sidebar-width.
export default function ResizableSidebar({ children }: { children: ReactNode }) {
  const sidebar = useRef<HTMLElement>(null)
  const [width, setWidth] = useState(readWidth)
  const [defaultWidth, setDefaultWidth] = useState(240)
  useLayoutEffect(() => { if (sidebar.current?.offsetWidth) setDefaultWidth(sidebar.current.offsetWidth) }, [])
  const currentWidth = width ?? defaultWidth

  function resize(next: number) {
    const clamped = clampWidth(next)
    setWidth(clamped)
    saveWidth(clamped)
  }

  function resizeWithKeys(event: KeyboardEvent) {
    const next = { ArrowLeft: currentWidth - keyboardStep, ArrowRight: currentWidth + keyboardStep, Home: minWidth, End: maxWidth }[event.key]
    if (next === undefined) return
    event.preventDefault()
    resize(next)
  }

  return (
    // The width overrides the variable, not `width`, so the narrow-screen rule can still set `width: auto`.
    <aside ref={sidebar} className="account-sidebar resizable-sidebar" style={width === null ? undefined : { '--sidebar-width': `${width}px` } as CSSProperties}>
      {children}
      <div
        className="sidebar-resizer"
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize sidebar"
        aria-valuemin={minWidth}
        aria-valuemax={maxWidth}
        aria-valuenow={currentWidth}
        tabIndex={0}
        onKeyDown={resizeWithKeys}
        onPointerDown={(event) => {
          if (event.button !== 0) return
          // Without this, the drag selects the page text.
          event.preventDefault()
          event.currentTarget.setPointerCapture(event.pointerId)
        }}
        onPointerMove={(event) => {
          if (event.currentTarget.hasPointerCapture(event.pointerId)) resize(event.clientX - sidebar.current!.getBoundingClientRect().left)
        }}
      />
    </aside>
  )
}
