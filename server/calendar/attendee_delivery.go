package calendar

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

type AttendeeDeliveryHost interface {
	DeliveryHost
	GetPost(string) (*model.Post, *model.AppError)
	UpdatePost(*model.Post) (*model.Post, *model.AppError)
}

type AttendeeDelivery struct {
	*ReminderDelivery
	host    AttendeeDeliveryHost
	service *Service
}

func NewAttendeeDelivery(host AttendeeDeliveryHost, store *SQLStore, service *Service, botID string, enabled func() bool) *AttendeeDelivery {
	return &AttendeeDelivery{ReminderDelivery: NewReminderDelivery(host, store, botID, enabled), host: host, service: service}
}

func (d *ReminderDelivery) attendeeAccess(event Event, user string) string {
	reason, err := d.checkAccess(event, Reminder{Kind: ReminderPersonal, RecipientID: user})
	if err != nil {
		return "permission_unavailable"
	}
	if reason != "" {
		return reason
	}
	if event.ChannelID == "" {
		return ""
	}
	member, e := d.host.GetChannelMember(event.ChannelID, user)
	if e != nil || member == nil {
		return "recipient_not_member"
	}
	return ""
}

func (d *AttendeeDelivery) Run() error {
	if !d.enabled() {
		return nil
	}
	invitations, err := d.store.claimInvitations(d.now())
	if err != nil {
		return failure("invitation claim failed", err)
	}
	var failures []error
	for _, v := range invitations {
		if e := d.sendInvitation(v); e != nil {
			failures = append(failures, e)
		}
	}
	notices, err := d.store.claimNotices(d.now())
	if err != nil {
		failures = append(failures, failure("change notice claim failed", err))
	}
	for _, v := range notices {
		if e := d.sendNotice(v); e != nil {
			failures = append(failures, e)
		}
	}
	return errors.Join(failures...)
}

const attendeeActionPath = "/plugins/dev.hialt.dancecard/api/v2/attendee-actions/"

func (d *AttendeeDelivery) sendInvitation(v invitationDelivery) error {
	event, revision, err := d.store.invitationTarget(v)
	reason := "event_missing"
	var postErr error
	if err == nil {
		reason = d.attendeeAccess(event, v.RecipientID)
		if event.ChannelID != "" {
			channel, e := d.host.GetChannel(event.ChannelID)
			if e != nil {
				reason = "channel_missing"
			} else if channel.Type == model.ChannelTypeDirect || channel.Type == model.ChannelTypeGroup {
				reason = "invitations_implicit"
			}
		}
		if reason == "" {
			body, channelID, buildReason := d.messageWithHeading(event, Reminder{Kind: ReminderPersonal, RecipientID: v.RecipientID}, "invitation")
			reason = buildReason
			if reason == "" {
				actions := []*model.PostAction{}
				for _, answer := range []string{"yes", "maybe", "no"} {
					actionID := model.NewId()
					actions = append(actions, &model.PostAction{Id: actionID, Name: reminderText("en", answer), Type: model.PostActionTypeButton, Integration: &model.PostActionIntegration{URL: invitationActionURL(event.calendarID(), actionID), Context: map[string]any{"response": answer, "invitation_id": v.ID, "event_id": v.EventID, "series_id": v.SeriesID, "revision": revision}}})
				}
				post := &model.Post{UserId: d.botID, ChannelId: channelID, Message: body}
				post.SetProps(map[string]any{"attachments": []*model.MessageAttachment{{Actions: actions}}})
				if !d.enabled() {
					reason = "reminders_disabled"
				} else if d.attendeeAccess(event, v.RecipientID) != "" {
					reason = "recipient_forbidden"
				} else if saved, e := d.host.CreatePost(post); e != nil {
					reason = "delivery_unknown"
					postErr = e
				} else {
					v.PostID = saved.Id
					v.Revision = revision
					reason = "delivered"
				}
			}
		}
	}
	if e := d.store.finishInvitation(v, reason); e != nil {
		return failure("invitation classification failed", e)
	}
	if reason == "delivery_unknown" {
		return failure("invitation post failed", postErr)
	}
	return nil
}

func (d *AttendeeDelivery) sendNotice(v noticeDelivery) error {
	parts := []string{}
	rendered := []Event{}
	channelID := ""
	count := 0
	for _, item := range v.Items {
		if !d.enabled() {
			break
		}
		if d.attendeeAccess(item.Event, v.RecipientID) != "" {
			continue
		}

		count++
		if count > 10 {
			continue
		}
		body, dm, reason := d.messageWithHeading(item.Event, Reminder{Kind: ReminderPersonal, RecipientID: v.RecipientID}, "changed")
		if reason != "" {
			continue
		}
		channelID = dm
		changes := []string{}
		for _, code := range item.Changes {
			changes = append(changes, reminderText("en", "change_"+code))
		}
		parts = append(parts, body+"\n"+strings.Join(changes, ", "))
		rendered = append(rendered, item.Event)
	}
	// Rendering can make host calls; recheck the retained snapshots once more
	// before posting so revoked/deleted scopes cannot survive that interval.
	filtered := []string{}
	for i, event := range rendered {
		if d.attendeeAccess(event, v.RecipientID) == "" {
			filtered = append(filtered, parts[i])
		}
	}
	parts = filtered
	count = 0
	for _, item := range v.Items {
		if d.attendeeAccess(item.Event, v.RecipientID) == "" {
			count++
		}
	}
	reason := "recipient_forbidden"
	var postErr error
	if len(parts) > 0 && d.enabled() {
		if count > 10 {
			parts = append(parts, fmt.Sprintf(reminderText("en", "more_changes"), count-10))
		}
		if _, err := d.host.CreatePost(&model.Post{UserId: d.botID, ChannelId: channelID, Message: strings.Join(parts, "\n\n")}); err == nil {
			reason = "delivered"
		} else {
			reason = "delivery_unknown"
			postErr = err
		}
	}
	if _, err := d.store.db.Exec("UPDATE dancecard_attendee_notices SET reason_code=$2 WHERE id=ANY(string_to_array($1,','))", strings.Join(v.BatchIDs, ","), reason); err != nil {
		return failure("change notice classification failed", err)
	}
	if reason == "delivery_unknown" {
		return failure("change notice post failed", postErr)
	}
	return nil
}

// Mattermost 11.7.0 and 12.1.0: server/channels/app/integration_action.go
// doPluginRequest sets Mattermost-User-Id from the current session.
// InvitationAction ignores the request's user, channel and context. Only the
// host-authenticated actor and context reloaded from our own bot post are used.
func (d *AttendeeDelivery) InvitationAction(c *plugin.Context, path, actor, actionID, postID string) model.PostActionIntegrationResponse {
	return d.invitationAction(c, path, actor, actionID, postID, "", nil)
}

func (d *AttendeeDelivery) InvitationActionCalendar(c *plugin.Context, path, actor, actionID, postID, id string) (model.PostActionIntegrationResponse, error) {
	var scopeErr error
	out := d.invitationAction(c, path, actor, actionID, postID, id, &scopeErr)
	return out, scopeErr
}

func invitationActionURL(id, action string) string {
	if strings.HasPrefix(id, "t:") {
		return "/plugins/dev.hialt.dancecard/api/v2/calendars/" + id + "/attendee-actions/" + action
	}
	return attendeeActionPath + action
}

func (d *AttendeeDelivery) invitationAction(c *plugin.Context, path, actor, actionID, postID, calendar string, scopeErr *error) (out model.PostActionIntegrationResponse) {
	rec := d.service.audit(c, "answerCalendarInvitation", path, actor)
	defer d.host.LogAuditRec(rec)
	if model.IsValidId(postID) {
		model.AddEventParameterToAuditRec(rec, "post_id", postID)
	}
	if ref, parseErr := ParseCalendarID(calendar); parseErr == nil {
		model.AddEventParameterToAuditRec(rec, "calendar_id", ref.ID())
	}
	out.EphemeralText = reminderText("en", "action_denied")
	if !model.IsValidId(actor) || !model.IsValidId(postID) || !model.IsValidId(actionID) {
		return out
	}
	post, e := d.host.GetPost(postID)
	if e != nil || post.UserId != d.botID {
		return out
	}
	var attachments []*model.MessageAttachment
	raw, err := json.Marshal(post.GetProp("attachments"))
	if err != nil || json.Unmarshal(raw, &attachments) != nil {
		return out
	}
	context := map[string]any{}
	for _, a := range attachments {
		for _, action := range a.Actions {
			if action != nil && action.Id == actionID && action.Integration != nil && calendar != "" && action.Integration.URL != invitationActionURL(calendar, actionID) {
				if scopeErr != nil {
					*scopeErr = ErrNotFound
				}
				return out
			}
			if action != nil && action.Id == actionID && action.Integration != nil && action.Integration.URL == invitationActionURL(calendar, actionID) {
				context = action.Integration.Context
			}
		}
	}
	answer, _ := context["response"].(string)
	if answer != "yes" && answer != "maybe" && answer != "no" {
		return out
	}
	id, _ := context["invitation_id"].(string)
	if !model.IsValidId(id) {
		return out
	}
	err = d.store.withInvitationAction(id, func(v invitationDelivery) error {
		if calendar != "" && v.CalendarID != calendar {
			return ErrNotFound
		}
		if calendar == "" && v.ChannelID == "" {
			return ErrNotFound
		}
		eventID, _ := context["event_id"].(string)
		seriesID, _ := context["series_id"].(string)
		revision, ok := context["revision"].(float64)
		if !ok || v.PostID != postID || v.RecipientID != actor || v.EventID != eventID || v.SeriesID != seriesID || float64(v.Revision) != revision {
			return ErrForbidden
		}
		event, _, lookupErr := d.store.invitationTarget(v)
		if lookupErr != nil {
			return lookupErr
		}
		if d.attendeeAccess(event, actor) != "" {
			return ErrForbidden
		}
		// The delivery revision authenticates the stored context, but later target
		// edits, invitations and reminders must not invalidate these buttons.
		service := d.service
		if v.ChannelID == "" {
			targetID := v.EventID
			if v.SeriesID != "" {
				targetID = v.SeriesID
			}
			var scopeErr error
			service, scopeErr = d.service.ScopeCalendar(c, path, actor, v.CalendarID, targetID, v.SeriesID != "")
			if scopeErr != nil {
				return scopeErr
			}
		}
		_, respondErr := service.Respond(c, path, actor, AttendeeTarget{EventID: v.EventID, SeriesID: v.SeriesID}, answer)
		if respondErr != nil {
			return respondErr
		}
		rec.Success()
		// Re-read under the action mutex so sequential button clicks cannot replace
		// a newer answer with an older display. Answers never enter logs or audits.
		latest, getErr := d.host.GetPost(postID)
		if getErr != nil {
			return errors.New("invitation update failed")
		}
		marker := reminderText("en", "answer_prefix")
		if at := strings.Index(latest.Message, "\n\n"+marker); at >= 0 {
			latest.Message = latest.Message[:at]
		}
		latest.Message += "\n\n" + marker + reminderText("en", answer)
		if _, updateErr := d.host.UpdatePost(latest); updateErr != nil {
			out.EphemeralText = reminderText("en", "answer_saved")
			return errors.New("invitation update failed")
		}
		out.EphemeralText = ""
		return nil
	})
	if errors.Is(err, ErrNotFound) && scopeErr != nil {
		*scopeErr = ErrNotFound
	}
	if errors.Is(err, ErrSeriesConflict) {
		out.EphemeralText = reminderText("en", "action_stale")
	}
	return out
}
