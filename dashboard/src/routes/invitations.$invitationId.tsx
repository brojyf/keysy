import { createFileRoute, redirect } from '@tanstack/react-router'
import { writeInvitationLink } from '../lib/invitation-link'

export const Route = createFileRoute('/invitations/$invitationId')({
  beforeLoad: ({ params }) => {
    writeInvitationLink(params.invitationId)
    throw redirect({ to: '/', replace: true })
  },
})
