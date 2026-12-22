package auditlog

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"
)

type Event struct {
	OrgID, Action, ActorEmail string
	Target                    string
	Details                   any
}

// Record writes one audit event in the caller's transaction.
func Record(tx *gorm.DB, event Event) error {
	details, err := json.Marshal(event.Details)
	if err != nil {
		return err
	}
	if string(details) == "null" {
		details = []byte("{}")
	}
	if details[0] != '{' {
		return errors.New("audit details must be a JSON object")
	}
	return tx.Exec(`INSERT INTO public.audit_events (org_id, action, actor_email, target, details)
		VALUES (?, ?, ?, NULLIF(?, ''), CAST(? AS jsonb))`,
		event.OrgID, event.Action, event.ActorEmail, event.Target, string(details)).Error
}
