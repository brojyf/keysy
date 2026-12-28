import { useEffect, type RefObject } from 'react'
import { createStoredSwitch } from './stored-switch'

export const { set: setKeyboardShortcuts, useSwitch: useKeyboardShortcuts } = createStoredSwitch('keysy-keyboard-shortcuts')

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
