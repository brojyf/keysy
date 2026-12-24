import { createRouter } from '@tanstack/react-router'
import { routeTree } from './routeTree.gen'

export function createDashboardRouter() {
  return createRouter({ routeTree, defaultRemountDeps: ({ params }) => params })
}
