const urgentDays = 7

export function formatExpiry(expiresOn: string, now = new Date()): { label: string; urgent: boolean } {
  const date = new Date(`${expiresOn}T00:00:00Z`)
  const days = (date.getTime() - Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())) / 86_400_000
  if (days < 0) return { label: 'Expired', urgent: true }
  if (days === 0) return { label: 'today', urgent: true }
  if (days <= urgentDays) return { label: days === 1 ? 'in 1 day' : `in ${days} days`, urgent: true }
  return { label: date.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }), urgent: false }
}
