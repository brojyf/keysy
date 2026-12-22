package secret

import (
	"github.com/brojyf/keysy/api/internal/auditlog"
	"gorm.io/gorm"
)

// auditDetails is the `details` of a secrets_updated audit event: what one save did to one folder (the event's target).
// It holds key names, never values.
type auditDetails struct {
	Added   []string       `json:"added,omitempty"`
	Changed []string       `json:"changed,omitempty"` // Keys that got a new value, under their new names.
	Renamed []auditRenamed `json:"renamed,omitempty"`
	Deleted []string       `json:"deleted,omitempty"`
}

type auditRenamed struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// recordAuditEvent writes one event in the save transaction when the save changed a secret.
func recordAuditEvent(tx *gorm.DB, orgID, actorEmail, folder string, details auditDetails) error {
	if len(details.Added)+len(details.Changed)+len(details.Renamed)+len(details.Deleted) == 0 {
		return nil
	}
	return auditlog.Record(tx, auditlog.Event{
		OrgID: orgID, Action: "secrets_updated", ActorEmail: actorEmail, Target: folder, Details: details,
	})
}
