import type { ReactNode } from 'react'
import { MoreIcon } from './account-table-controls'
import IconButton from './icon-button'
import { placeRowMenu } from '../lib/row-menu'

export default function MoreMenu({ id, label, disabled, children }: { id: string; label: string; disabled?: boolean; children: ReactNode }) {
  return (
    <>
      <IconButton shape="square" popoverTarget={id} aria-label={label} disabled={disabled}><MoreIcon /></IconButton>
      <div id={id} className="account-menu account-row-menu" popover="auto" onBeforeToggle={placeRowMenu}>{children}</div>
    </>
  )
}
