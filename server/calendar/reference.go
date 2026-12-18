package calendar

import (
	"fmt"
	"net/http"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// CalendarRef identifies immutable ownership. Its private fields prevent callers
// from constructing a reference whose kind and owner disagree with its ID.
// Parsing establishes identity only; ResolveCalendar establishes caller access.
type CalendarRef struct{ kind, owner string }

const (
	CalendarChannel  = "channel"
	CalendarPersonal = "personal"
	CalendarTeam     = "team"
)

func ParseCalendarID(id string) (CalendarRef, error) {
	if len(id) != 28 || id[1] != ':' || !model.IsValidId(id[2:]) {
		return CalendarRef{}, ErrInvalidID
	}
	// The SQL owner constraint uses canonical Mattermost IDs. IsValidId also
	// accepts uppercase/Unicode letters, which cannot name a calendar root.
	for _, b := range []byte(id[2:]) {
		if (b < 'a' || b > 'z') && (b < '0' || b > '9') {
			return CalendarRef{}, ErrInvalidID
		}
	}
	kind := ""
	switch id[0] {
	case 'c':
		kind = CalendarChannel
	case 'p':
		kind = CalendarPersonal
	case 't':
		kind = CalendarTeam
	default:
		return CalendarRef{}, ErrInvalidID
	}
	return CalendarRef{kind: kind, owner: id[2:]}, nil
}

func (r CalendarRef) ID() string {
	switch r.kind {
	case CalendarChannel:
		return "c:" + r.owner
	case CalendarPersonal:
		return "p:" + r.owner
	case CalendarTeam:
		return "t:" + r.owner
	}
	return ""
}
func (r CalendarRef) Kind() string    { return r.kind }
func (r CalendarRef) OwnerID() string { return r.owner }

// CalendarMetadata describes an implicit calendar without writing a storage root.
// Capabilities are hints; mutations must recheck permissions under their lock.
type CalendarMetadata struct {
	ID           string               `json:"id"`
	Kind         string               `json:"kind"`
	Name         string               `json:"name"`
	ChannelID    string               `json:"channel_id,omitempty"`
	UserID       string               `json:"user_id,omitempty"`
	TeamID       string               `json:"team_id,omitempty"`
	Color        string               `json:"color"`
	Capabilities CalendarCapabilities `json:"capabilities"`
}

type CalendarCapabilities struct {
	Create    bool `json:"create"`
	Manage    bool `json:"manage"`
	Reminders bool `json:"reminders"`
	Attendees bool `json:"attendees"`
}

// ResolveCalendar is the new routes' permission boundary (R-CAL-6–8, D-52/56).
// It resolves the host owner on every call, including empty calendars. A missing
// owner or unreadable calendar has the same result, even for system admins.
func (s *Service) ResolveCalendar(c *plugin.Context, path, actor, id string) (ref CalendarRef, metadata CalendarMetadata, err error) {
	ref, err = ParseCalendarID(id)
	if err != nil {
		return ref, metadata, err
	}
	defer func() {
		if err != nil {
			rec := s.audit(c, "viewCalendar", path, actor)
			model.AddEventParameterToAuditRec(rec, "calendar_id", ref.ID())
			s.host.LogAuditRec(rec)
		}
	}()
	name, archived, err := s.readCalendar(actor, ref)
	if err != nil {
		return ref, metadata, err
	}
	metadata = CalendarMetadata{ID: ref.ID(), Kind: ref.kind, Name: name, Color: "indigo"}
	caps := CalendarCapabilities{Reminders: !archived && s.remindersAllowed(), Attendees: ref.kind != CalendarPersonal}
	switch ref.kind {
	case CalendarPersonal:
		metadata.UserID, metadata.Color = ref.owner, "indigo"
		caps.Create, caps.Manage = true, true
	case CalendarTeam:
		metadata.TeamID, metadata.Color = ref.owner, "teal"
		caps.Create = !archived
		caps.Manage = !archived && s.host.HasPermissionToTeam(actor, ref.owner, model.PermissionManageTeam)
	case CalendarChannel:
		metadata.ChannelID, metadata.Color = ref.owner, "blue"
		caps.Create = !archived && s.host.HasPermissionToChannel(actor, ref.owner, model.PermissionCreatePost)
		channel, appErr := s.host.GetChannel(ref.owner)
		if appErr != nil {
			return ref, CalendarMetadata{}, calendarLookupError("channel", appErr)
		}
		caps.Manage = !archived && channel.Type != model.ChannelTypeDirect && channel.Type != model.ChannelTypeGroup && s.host.HasPermissionToChannel(actor, ref.owner, model.PermissionManageChannelRoles)
	}
	metadata.Capabilities = caps
	return ref, metadata, nil
}

func calendarLookupError(kind string, err *model.AppError) error {
	if err.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("calendar: get %s: %w", kind, err)
}

// readCalendar never assumes that team permissions imply membership. In
// particular, manage_system and manage_team cannot bypass a revoked membership.
func (s *Service) readCalendar(actor string, ref CalendarRef) (name string, archived bool, err error) {
	if !model.IsValidId(actor) {
		return "", false, ErrNotFound
	}
	switch ref.kind {
	case CalendarPersonal:
		if actor != ref.owner {
			return "", false, ErrNotFound
		}
		user, appErr := s.host.GetUser(ref.owner)
		if appErr != nil {
			return "", false, calendarLookupError("user", appErr)
		}
		if user == nil {
			return "", false, ErrNotFound
		}
		return Message("personal_calendar"), false, nil
	case CalendarTeam:
		membership, appErr := s.host.GetTeamMember(ref.owner, actor)
		if appErr != nil {
			return "", false, calendarLookupError("team membership", appErr)
		}
		if membership == nil || membership.DeleteAt != 0 || !s.host.HasPermissionToTeam(actor, ref.owner, model.PermissionViewTeam) {
			return "", false, ErrNotFound
		}
		team, appErr := s.host.GetTeam(ref.owner)
		if appErr != nil {
			return "", false, calendarLookupError("team", appErr)
		}
		if team == nil {
			return "", false, ErrNotFound
		}
		return team.DisplayName, team.DeleteAt != 0, nil
	case CalendarChannel:
		if !s.host.HasPermissionToChannel(actor, ref.owner, model.PermissionReadChannel) {
			return "", false, ErrNotFound
		}
		channel, appErr := s.host.GetChannel(ref.owner)
		if appErr != nil {
			return "", false, calendarLookupError("channel", appErr)
		}
		if channel == nil {
			return "", false, ErrNotFound
		}
		name := channel.DisplayName
		if name == "" {
			switch channel.Type {
			case model.ChannelTypeDirect:
				name = Message("direct_calendar")
			case model.ChannelTypeGroup:
				name = Message("group_calendar")
			default:
				name = channel.Name
			}
			if name == "" {
				name = Message("channel_calendar")
			}
		}
		return name, channel.DeleteAt != 0, nil
	}
	return "", false, ErrInvalidID
}

// checkCalendarWrite is shared by create, editor-only and self-service writes.
// creator=="" permits creation/self-service; a nonempty creator requires edit
// permission. Call it again inside the calendar transaction before any mutation.
func (s *Service) checkCalendarWrite(actor string, ref CalendarRef, creator string) error {
	_, archived, err := s.readCalendar(actor, ref)
	if err != nil {
		return err
	}
	if archived {
		return ErrForbidden
	}
	switch ref.kind {
	case CalendarPersonal:
		return nil
	case CalendarTeam:
		if creator == "" || creator == actor || s.host.HasPermissionToTeam(actor, ref.owner, model.PermissionManageTeam) {
			return nil
		}
		return ErrForbidden
	case CalendarChannel:
		base := *s
		base.scope = nil
		if creator == "" {
			return base.checkCanCreate(actor, ref.owner)
		}
		return base.checkCanModify(actor, Event{ChannelID: ref.owner, CreatorID: creator})
	}
	return ErrInvalidID
}
