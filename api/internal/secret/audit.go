package secret

import (
	"encoding/json"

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

// queueAuditEvent adds the event to the outbox in the save transaction. A save that changed nothing queues nothing.
func queueAuditEvent(tx *gorm.DB, orgID, actorEmail, folder string, details auditDetails) error {
	if len(details.Added)+len(details.Changed)+len(details.Renamed)+len(details.Deleted) == 0 {
		return nil
	}
	payload, err := json.Marshal(struct {
		OrgID      string       `json:"org_id"`
		Action     string       `json:"action"`
		ActorEmail string       `json:"actor_email"`
		Target     string       `json:"target"`
		Details    auditDetails `json:"details"`
	}{orgID, "secrets_updated", actorEmail, folder, details})
	if err != nil {
		return err
	}
	return tx.Exec("INSERT INTO public.outbox (type, payload) VALUES ('audit', CAST(? AS jsonb))", string(payload)).Error
}
