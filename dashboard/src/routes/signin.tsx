import { createFileRoute } from '@tanstack/react-router'
import SignInCard from '../components/sign-in-card'

// The router loads a split page before the session check starts, so sign-in stays in the entry chunk.
export const Route = createFileRoute('/signin')({ codeSplitGroupings: [], component: () => <SignInCard />, head: () => ({ meta: [{ title: 'Sign in | Keysy' }] }) })
