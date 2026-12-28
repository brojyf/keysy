import { useEffect, useState } from 'react'

export function useSecretSelection(keys: string[]) {
  const [selection, setSelection] = useState<{ keys: string[]; anchor?: string } | null>(null)
  const selecting = selection !== null
  const selected = keys.filter((key) => selection?.keys.includes(key))
  if (selection && (!keys.length || selection.keys.some((key) => !keys.includes(key)))) setSelection(keys.length ? { ...selection, keys: selected } : null)

  useEffect(() => {
    if (!selecting) return
    function leaveOnEscape(event: KeyboardEvent) {
      if (event.key !== 'Escape' || event.defaultPrevented || document.querySelector('dialog[open], :popover-open') || (event.target as Element).closest('input:not([type="checkbox"]), textarea')) return
      setSelection(null)
    }
    document.addEventListener('keydown', leaveOnEscape)
    return () => document.removeEventListener('keydown', leaveOnEscape)
  }, [selecting])

  function toggle(key: string, range: boolean) {
    const to = keys.indexOf(key)
    const anchor = range && selection?.anchor ? keys.indexOf(selection.anchor) : -1
    const from = anchor === -1 ? to : anchor
    const span = keys.slice(Math.min(from, to), Math.max(from, to) + 1)
    setSelection({ anchor: key, keys: selected.includes(key) ? selected.filter((item) => !span.includes(item)) : [...new Set([...selected, ...span])] })
  }

  return {
    selecting,
    selected,
    toggle,
    selectAll: (checked: boolean) => setSelection({ keys: checked ? keys : [] }),
    start: () => setSelection({ keys: [] }),
    cancel: () => setSelection(null),
  }
}
