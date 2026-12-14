import { ArrowUp, Paperclip, Pencil } from 'lucide-react'
import AgentSpark from './agent-spark'
import IconButton from './icon-button'
import './agent-panel.css'

const suggestions = [
  'Which services can read STRIPE_SECRET_KEY?',
  'Give search access to the OpenAI key',
  'Which secrets expire this month?',
]

// UI stub of Figma 27.1 Agent · Open. It stays mounted while closed, so a draft survives a toggle.
export default function AgentPanel({ open }: { open: boolean }) {
  return (
    <aside id="agent-panel" className="agent-panel" aria-labelledby="agent-panel-title" inert={!open} data-open={open || undefined}>
      <div className="agent-panel-inner">
        <header className="agent-panel-head">
          <AgentSpark size={22} />
          <h2 id="agent-panel-title">Agent</h2>
          <IconButton shape="square" aria-label="New chat">
            <Pencil size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
          </IconButton>
        </header>
        <div className="agent-panel-messages">
          <p>Ask the agent to find, move, or import secrets, or drop a .env file here. It proposes changes, and you choose whether to apply them. It never sees secret values.</p>
          <div className="agent-suggestions">
            {suggestions.map((suggestion) => <button key={suggestion} className="agent-suggestion" type="button">{suggestion}</button>)}
          </div>
        </div>
        <form className="agent-composer" onSubmit={(event) => event.preventDefault()}>
          <div className="agent-composer-input">
            <IconButton shape="square" aria-label="Attach file">
              <Paperclip size={16} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
            </IconButton>
            <textarea aria-label="Ask the agent" placeholder="Ask the agent" rows={1} />
            <button className="agent-send" type="submit" aria-label="Send" disabled>
              <ArrowUp size={14} strokeWidth={2} absoluteStrokeWidth aria-hidden />
            </button>
          </div>
          <p className="agent-notice">AI can make mistakes.</p>
        </form>
      </div>
    </aside>
  )
}
