import { useEffect, useSyncExternalStore, type RefObject } from 'react'

const storageKey = 'keysy-keyboard-shortcuts'
const listeners = new Set<() => void>()
let unstored: boolean | undefined

function getShortcuts() {
  if (unstored !== undefined) return unstored
  try {
    return localStorage.getItem(storageKey) !== 'off'
  } catch {
    return true
  }
}

export function setKeyboardShortcuts(on: boolean) {
  try {
    if (on) localStorage.removeItem(storageKey)
    else localStorage.setItem(storageKey, 'off')
    unstored = undefined
  } catch {
    unstored = on
  }
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

export function useKeyboardShortcuts() {
  return useSyncExternalStore(subscribe, getShortcuts)
}

export function useShiftShortcut(key: string, button: RefObject<HTMLButtonElement | null>, enabled: boolean) {
  useEffect(() => {
    if (!enabled) return
    function onKeyDown(event: KeyboardEvent) {
      if (event.key.toLowerCase() !== key || !event.shiftKey || event.metaKey || event.ctrlKey || event.altKey || event.repeat || event.isComposing || event.defaultPrevented) return
      if ((event.target as Element).closest?.('input, textarea, select, [contenteditable]:not([contenteditable="false"])')) return
      if (!button.current || button.current.disabled || document.querySelector('dialog[open], :popover-open')) return
      event.preventDefault()
      button.current.click()
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [key, button, enabled])
}
