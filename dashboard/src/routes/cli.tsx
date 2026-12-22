import { createFileRoute } from '@tanstack/react-router'
import CLILogin from '../components/cli-login'

function CLIPage() {
  return <CLILogin challenge={Route.useSearch().challenge} />
}

export const Route = createFileRoute('/cli')({
  validateSearch: (search) => ({ challenge: typeof search.challenge === 'string' ? search.challenge : '' }),
  component: CLIPage,
  head: () => ({ meta: [{ title: 'Sign in to Keysy CLI | Keysy' }] }),
})
