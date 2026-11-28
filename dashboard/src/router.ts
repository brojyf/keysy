import { createRouter } from '@tanstack/react-router'
import { routeTree } from './routeTree.gen'

// Remount a page when its params change, such as switching organizations, so requests started on the
// previous organization's page cannot update the new one.
export function createDashboardRouter() {
  return createRouter({ routeTree, defaultRemountDeps: ({ params }) => params })
}
