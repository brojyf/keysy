import './invite-member-dialog.css'

export type InvitationRole = 'admin' | 'developer'

// The Role radios of Invite member and Resend invitation.
export default function InvitationRoleField({ name, role, disabled = false, onChange }: {
  name: string
  role: InvitationRole
  disabled?: boolean
  onChange: (role: InvitationRole) => void
}) {
  return (
    <fieldset className="invite-role dialog-field">
      <legend>Role</legend>
      <div className="invite-options">
        {(['admin', 'developer'] as const).map((option) => (
          <label key={option}>
            <input
              type="radio"
              name={name}
              value={option}
              checked={role === option}
              disabled={disabled}
              onChange={() => onChange(option)}
            />
            {option === 'admin' ? 'Admin' : 'Developer'}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
