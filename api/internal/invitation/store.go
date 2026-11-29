package invitation

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expiresAt"` // UTC
}

// The SQL and Go code use these values. The migrations and the OpenAPI spec state both in words;
// api/README.md states the 7 days.
const (
	expiryHours = 7 * 24 // An invitation expires 7 days (168 hours) after started_at, whatever the session time zone.
	windowSends = 50     // An org sends at most 50 invitation emails per 24-hour window.
)

// WebAppURL is the dashboard origin. Invitation emails link to its /invitations/{id} page.
type Store struct {
	DB        *gorm.DB
	WebAppURL string
}

// List reports visibility separately so an authorized empty org returns an empty array.
// The order is not specified; clients sort the list.
func (s Store) List(ctx context.Context, userID, orgID string) ([]Invitation, bool, error) {
	invitations := make([]Invitation, 0)
	err := s.DB.WithContext(ctx).Raw(`SELECT invitations.id, invitations.email, invitations.role,
		CASE WHEN invitations.started_at + make_interval(hours => ?) <= now() THEN 'expired' ELSE 'pending' END AS status,
		invitations.started_at + make_interval(hours => ?) AS expires_at
		FROM public.orgs AS orgs
		JOIN public.members AS caller ON caller.org_id = orgs.id
		JOIN public.profiles AS caller_profile ON caller_profile.id = caller.user_id AND caller_profile.deleted_at IS NULL
		LEFT JOIN public.invitations AS invitations ON invitations.org_id = orgs.id
		WHERE orgs.id = ? AND caller.user_id = ?`, expiryHours, expiryHours, orgID, userID).Scan(&invitations).Error
	if err != nil || len(invitations) == 0 {
		return nil, false, err
	}
	// A visible org without invitations produces one row with a null invitation ID.
	if invitations[0].ID == "" {
		invitations = invitations[:0]
	}
	for i := range invitations {
		invitations[i].ExpiresAt = invitations[i].ExpiresAt.UTC()
	}
	return invitations, true, nil
}

type InviteeInvitation struct {
	ID             string `json:"id"`
	OrgName        string `json:"orgName"`
	Role           string `json:"role"`
	InvitedByEmail string `json:"invitedByEmail"`
}

func (s Store) ListForInvitee(ctx context.Context, userID string) ([]InviteeInvitation, error) {
	invitations := make([]InviteeInvitation, 0)
	err := s.DB.WithContext(ctx).Raw(`SELECT invitations.id, orgs.name AS org_name, invitations.role, invitations.invited_by_email
		FROM public.profiles AS profiles
		JOIN public.invitations AS invitations ON invitations.email = lower(profiles.email)
		JOIN public.orgs AS orgs ON orgs.id = invitations.org_id
		WHERE profiles.id = ? AND profiles.deleted_at IS NULL
			AND invitations.started_at + make_interval(hours => ?) > now()
		ORDER BY invitations.started_at DESC, invitations.id`, userID, expiryHours).Scan(&invitations).Error
	return invitations, err
}
