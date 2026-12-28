import { useSyncExternalStore } from 'react'

export function createStoredSwitch(storageKey: string) {
  const listeners = new Set<() => void>()
  let unstored: boolean | undefined

  function getSnapshot() {
    if (unstored !== undefined) return unstored
    try {
      return localStorage.getItem(storageKey) !== 'off'
    } catch {
      return true
    }
  }

  function set(on: boolean) {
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
    function onStorage(event: StorageEvent) {
      if (event.key === storageKey || event.key === null) listener()
    }

    listeners.add(listener)
    window.addEventListener('storage', onStorage)
    return () => {
      listeners.delete(listener)
      window.removeEventListener('storage', onStorage)
    }
  }

  function useSwitch() {
    return useSyncExternalStore(subscribe, getSnapshot)
  }

  return { set, useSwitch }
}
