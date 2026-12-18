package calendar

import "github.com/mattermost/mattermost/server/public/model"

const (
	CodeResponseInvalid     = "response_invalid"
	CodeInviteeInvalid      = "invitee_invalid"
	CodeInviteeLimit        = "invitee_limit"
	CodeInvitationsImplicit = "invitations_implicit"
	MaxInvitees             = 100
	MaxInvitationBatch      = 50
)

// AttendeeTarget resolves either a single event, a series default, or one
// stored occurrence. OccurrenceID is internal; HTTP callers use its event URL.
type AttendeeTarget struct {
	EventID, SeriesID, OccurrenceID string
	ExpectedRevision                int64
}

func (t AttendeeTarget) reminderTarget() ReminderTarget {
	return ReminderTarget{EventID: t.EventID, SeriesID: t.SeriesID}
}

type AttendeeResponse struct {
	UserID   string `json:"user_id"`
	Response string `json:"response"`
	Source   string `json:"source"`
}
type AttendeeCounts struct {
	Invited int `json:"invited"`
	Yes     int `json:"yes"`
	Maybe   int `json:"maybe"`
	No      int `json:"no"`
}
type AttendeeList struct {
	Invited        []string           `json:"invited"`
	Responses      []AttendeeResponse `json:"responses"`
	Counts         AttendeeCounts     `json:"counts"`
	SeriesRevision int64              `json:"series_revision,omitempty"`
}
type InvitationRequest struct {
	UserIDs                []string `json:"user_ids"`
	ExpectedSeriesRevision *int64   `json:"expected_series_revision,omitempty"`
}
type AttendeeResult struct {
	Changed        bool   `json:"-"`
	SeriesRevision int64  `json:"series_revision,omitempty"`
	EventID        string `json:"-"`
}

// Membership resolves active current members through the host API, not host
// SQL tables. The callback runs under the channel lock for writes.
type (
	AttendeeMembership func() (map[string]bool, error)
	AttendeeStore      interface {
		ListAttendees(AttendeeTarget) (AttendeeList, error)
		ChangeResponse(AttendeeTarget, string, string, func() error) (AttendeeResult, error)
		ChangeInvitations(AttendeeTarget, []string, bool, int64, int64, AttendeeMembership) (AttendeeResult, error)
	}
)

func validateInvitees(ids []string) error {
	if len(ids) == 0 || len(ids) > MaxInvitationBatch {
		return invalid(CodeInviteeLimit, "supply 1 to 50 invitees per request")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !model.IsValidId(id) || seen[id] {
			return invalid(CodeInviteeInvalid, "invitees must be distinct valid user IDs")
		}
		seen[id] = true
	}
	return nil
}
