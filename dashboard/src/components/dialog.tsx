import { CircleAlert } from 'lucide-react'
import { useId, type ReactNode, type Ref } from 'react'
import { closeDialog } from '../lib/dialog-controls'
import Button from './button'

type DialogProps = {
  ref: Ref<HTMLDialogElement>
  title: string
  // The ID of the paragraph that says what the dialog will do; screen readers read it when the dialog opens.
  describedBy?: string
  alert?: boolean
  closable?: boolean
  cancelLabel?: string
  onClose?: () => void
  action?: ReactNode
  children: ReactNode
}

export default function Dialog({ ref, title, describedBy, alert = false, closable = true, cancelLabel = 'Cancel', onClose, action, children }: DialogProps) {
  const titleId = useId()
  return (
    <dialog className="dialog" ref={ref} aria-labelledby={titleId} aria-describedby={describedBy} onClose={onClose} onCancel={(event) => {
      event.preventDefault()
      if (closable) void closeDialog(event.currentTarget)
    }}>
      <h2 id={titleId}>{alert && <CircleAlert size={16} aria-hidden className="dialog-alert" />}{title}</h2>
      {children}
      <div className="dialog-actions">
        <Button disabled={!closable} onClick={(event) => void closeDialog(event.currentTarget.closest('dialog')!)}>{cancelLabel}</Button>
        {action}
      </div>
    </dialog>
  )
}
