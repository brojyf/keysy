import { createFileRoute, redirect } from '@tanstack/react-router'
import { takeCLILogin } from '../lib/cli-login'

export const Route = createFileRoute('/')({
  beforeLoad: () => {
    const challenge = takeCLILogin()
    if (challenge) throw redirect({ to: '/cli', search: { challenge }, replace: true })
    throw redirect({ to: '/secrets', replace: true })
  },
})
