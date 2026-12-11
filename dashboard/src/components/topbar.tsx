import { Bug, Search } from 'lucide-react'
import AgentSpark from './agent-spark'
import { useCurrentUser } from './current-user'
import IconButton from './icon-button'
import InboxMenu from './inbox-menu'
import OrganizationMenu from './organization-menu'
import KeysySymbol from './keysy-symbol'
import { useTooltipDismissal } from '../lib/use-tooltip-dismissal'

// Figma icons with no lucide equivalent.
function QuestionMarkIcon() {
  return (
    <svg width="15" height="15" viewBox="0 0 15 15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d="M5 5a2.5 2.5 0 1 1 3.75 2.16C8 7.6 7.5 8.16 7.5 9v.38" />
      <path d="M7.5 12.5h.01" />
    </svg>
  )
}

function AgentSparkIcon() {
  return (
    <svg className="topbar-spark-icon" width="15" height="15" viewBox="0 0 15 15" fill="currentColor" stroke="currentColor" strokeWidth="1.25" strokeLinejoin="round" aria-hidden>
      <path d="M7.5 1.875 8.625 4.8125 11.5625 5.9375 8.625 7.0625 7.5 10 6.375 7.0625 3.4375 5.9375 6.375 4.8125ZM11.875 9.375l.5 1.375 1.375.5-1.375.5-.5 1.375-.5-1.375L10 11.25l1.375-.5Z" />
    </svg>
  )
}

export default function Topbar({ agentOpen, onAgentToggle }: { agentOpen: boolean; onAgentToggle: () => void }) {
  const tooltipRef = useTooltipDismissal()
  const { organization } = useCurrentUser()
  const organizationName = organization?.name
  return (
    <header ref={tooltipRef} className={`topbar${organizationName ? '' : ' topbar-account-only'}`}>
      <span className="topbar-logo">
        <KeysySymbol size={24} />
      </span>
      {organizationName && (
        <>
          <OrganizationMenu />
          <button className="topbar-search" type="button" aria-label="Search">
            <Search size={14} strokeWidth={1.17} absoluteStrokeWidth aria-hidden />
            <span className="topbar-search-placeholder">Search</span>
            <kbd>⌘K</kbd>
          </button>
        </>
      )}
      <IconButton aria-label="Report issue" data-tooltip="Report issue">
        <Bug size={15} strokeWidth={1.5} absoluteStrokeWidth aria-hidden />
      </IconButton>
      <IconButton aria-label="Support" data-tooltip="Support">
        <QuestionMarkIcon />
      </IconButton>
      <InboxMenu />
      {organizationName && (
        <>
          <hr className="topbar-divider" />
          <IconButton
            aria-label={agentOpen ? 'Close agent' : 'Open agent'}
            data-tooltip={agentOpen ? 'Close agent' : 'Open agent'}
            aria-controls="agent-panel"
            aria-expanded={agentOpen}
            onClick={onAgentToggle}
          >
            {agentOpen ? <AgentSpark size={26} /> : <AgentSparkIcon />}
          </IconButton>
        </>
      )}
    </header>
  )
}
