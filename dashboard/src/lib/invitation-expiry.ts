const dayMs = 24 * 60 * 60 * 1000

// Figma People · Invitations › Invitations · Expiry tooltip: whole days left at `now`; less than one day reads "today".
export function expiryLabel(expiresAt: string, now: number) {
  const days = Math.floor((Date.parse(expiresAt) - now) / dayMs)
  if (days < 1) return 'Expires today'
  return `Expires in ${days} ${days === 1 ? 'day' : 'days'}`
}
