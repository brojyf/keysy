const key = 'keysy-invitation-link'

export function readInvitationLink() {
  try { return window.sessionStorage.getItem(key) } catch { return null }
}

export function writeInvitationLink(id: string) {
  try { window.sessionStorage.setItem(key, id) } catch { }
}

export function removeInvitationLink() {
  try { window.sessionStorage.removeItem(key) } catch { }
}
