import type { MouseEvent } from 'react'
import MoreMenu from './more-menu'

export default function SecretRowMenu({ name, disabled, moveDisabled, onMove, onDelete }: { name: string; disabled: boolean; moveDisabled?: boolean; onMove: () => void; onDelete: () => void }) {
  const run = (action: () => void) => (event: MouseEvent<HTMLButtonElement>) => {
    event.currentTarget.closest<HTMLElement>('[popover]')!.hidePopover()
    action()
  }
  return (
    <MoreMenu id={`secret-menu-${name}`} label={`More actions for ${name}`} disabled={disabled}>
      <button className="account-menu-item" type="button" disabled={moveDisabled} onClick={run(onMove)}>Move</button>
      <button className="account-menu-item account-menu-sign-out" type="button" onClick={run(onDelete)}>Delete</button>
    </MoreMenu>
  )
}
