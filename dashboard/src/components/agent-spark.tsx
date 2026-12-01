// Mirrors the Figma Spark component: a gradient circle with two white sparkles.
export default function AgentSpark({ size }: { size: number }) {
  return (
    <span className="agent-spark" style={{ width: size, height: size }} aria-hidden>
      <svg width={size} height={size} viewBox="0 0 20 20" fill="currentColor">
        <path d="M9.3 5.714 10.204 8.143 12.633 9.048 10.204 9.952 9.3 12.381 8.395 9.952 5.966 9.048 8.395 8.143ZM12.633 11.429 13.014 12.476 14.061 12.857 13.014 13.238 12.633 14.286 12.252 13.238 11.204 12.857 12.252 12.476Z" />
      </svg>
    </span>
  )
}
