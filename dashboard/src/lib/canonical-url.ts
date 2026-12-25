export function canonicalURL({ origin, pathname, search, hash }: Pick<Location, 'origin' | 'pathname' | 'search' | 'hash'>) {
  const canonicalPath = pathname.replace(/\/+$/, '') || '/'
  return canonicalPath === pathname ? undefined : origin + canonicalPath + search + hash
}
