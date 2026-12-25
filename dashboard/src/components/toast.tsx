import { Check } from 'lucide-react'
import { useEffect, useState } from 'react'
import './toast.css'

export type ToastMessage = { id: number; text: string }

const visibleMs = 4000
const exitMs = 160

export default function Toast({ message, onDone }: { message: ToastMessage | null; onDone: (id: number) => void }) {
  return (
    <div className="toast-region" role="status">
      {message && <ToastItem key={message.id} message={message} onDone={onDone} />}
    </div>
  )
}

function ToastItem({ message, onDone }: { message: ToastMessage; onDone: (id: number) => void }) {
  const [closing, setClosing] = useState(false)
  useEffect(() => {
    const close = setTimeout(() => setClosing(true), visibleMs)
    const done = setTimeout(() => onDone(message.id), visibleMs + exitMs)
    return () => {
      clearTimeout(close)
      clearTimeout(done)
    }
  }, [message.id, onDone])

  return (
    <div className="toast" data-closing={closing || undefined}>
      <Check size={16} aria-hidden />
      {message.text}
    </div>
  )
}
