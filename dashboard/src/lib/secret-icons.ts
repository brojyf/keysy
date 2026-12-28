import { useSyncExternalStore } from 'react'

const storageKey = 'keysy-secret-icons'
const listeners = new Set<() => void>()
let unstored: boolean | undefined

function getSecretIcons() {
  if (unstored !== undefined) return unstored
  try {
    return localStorage.getItem(storageKey) !== 'off'
  } catch {
    return true
  }
}

export function setSecretIcons(on: boolean) {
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

export function useSecretIcons() {
  return useSyncExternalStore(subscribe, getSecretIcons)
}
