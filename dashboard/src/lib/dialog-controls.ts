import { exitAnimationFinished } from './exit-animation'

export function openDialog(dialog: HTMLDialogElement) {
  // https://bugs.webkit.org/show_bug.cgi?id=247416
  dialog.autofocus = true
  dialog.showModal()
}

export async function closeDialog(dialog: HTMLDialogElement) {
  dialog.dataset.closing = ''
  await exitAnimationFinished(dialog)
  dialog.close()
  delete dialog.dataset.closing
}
