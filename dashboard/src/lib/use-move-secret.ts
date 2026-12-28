import { useQueryClient } from '@tanstack/react-query'
import { useCurrentUser } from '../components/current-user'
import { applyMove } from './secret-drafts'
import { moveSecrets, secretFolderQueryOptions, type SecretFolder } from './secret-queries'

export function useMoveSecret() {
  const { user, organization, onSignedOut } = useCurrentUser()
  const queryClient = useQueryClient()

  return async (key: string, from: string, to: string) => {
    const result = await moveSecrets(organization!.id, [key], from, to)
    if (result === 'signed-out') { onSignedOut(); return result }
    const { queryKey } = secretFolderQueryOptions(user.id, organization!.id, organization!.role, onSignedOut)
    if (result === 'moved') queryClient.setQueryData<SecretFolder[]>(queryKey, (folders) => folders && applyMove(folders, [key], from, to))
    void queryClient.invalidateQueries({ queryKey })
    return result
  }
}
