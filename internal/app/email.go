package app

import (
	"context"
	"errors"
	"sort"
	"time"

	protocol "github.com/arkurl/mallowen-protocol"

	"github.com/arkurl/Mallowen/internal/syncer"
)

// EmailReminderJobs builds the future email reminder schedule from local
// reminders and open todos. Generic mode omits all task content so it never
// leaves the device; full mode includes title, note, project and due time.
func (a *App) EmailReminderJobs(contentMode string) []protocol.EmailReminder {
	byID := make(map[string]struct {
		title   string
		note    string
		project string
		dueAt   int64
		open    bool
	}, len(a.AllTodos))
	projectNames := make(map[string]string, len(a.Projects))
	for _, p := range a.Projects {
		projectNames[p.ID] = p.Name
	}
	for _, t := range a.AllTodos {
		byID[t.ID] = struct {
			title   string
			note    string
			project string
			dueAt   int64
			open    bool
		}{title: t.Title, note: t.NoteMD, project: projectNames[t.ProjectID], dueAt: t.DueAt, open: t.Status == 0 && t.DeletedAt == 0}
	}
	now := time.Now()
	jobs := make([]protocol.EmailReminder, 0, len(a.Reminders))
	for _, r := range a.Reminders {
		if !r.Enabled || r.FireAt <= 0 {
			continue
		}
		t, ok := byID[r.TodoID]
		if !ok {
			continue
		}
		if !time.UnixMicro(r.FireAt).After(now) || !t.open {
			continue
		}
		tz := r.Timezone
		if tz == "" {
			tz = time.Local.String()
		}
		job := protocol.EmailReminder{
			ReminderID: r.ID,
			TodoID:     r.TodoID,
			FireAt:     r.FireAt,
			Timezone:   tz,
		}
		if contentMode == protocol.EmailContentFull {
			job.Title = truncateRunes(t.title, 200)
			job.Body = truncateRunes(t.note, 2000)
			job.Project = truncateRunes(t.project, 120)
			if t.dueAt > 0 {
				job.DueAt = t.dueAt
			}
		}
		jobs = append(jobs, job)
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].FireAt != jobs[j].FireAt {
			return jobs[i].FireAt < jobs[j].FireAt
		}
		return jobs[i].ReminderID < jobs[j].ReminderID
	})
	return jobs
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// SyncEmailReminders updates the relay's reminder schedule from the current
// local state. It is a no-op when no channel is enabled or ready. The caller
// should run a normal sync first so the cursor and local rows are current.
func (a *App) SyncEmailReminders(ctx context.Context, client *syncer.Client) (protocol.EmailScheduleResult, error) {
	emailCfg, err := client.EmailConfig(ctx)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	wxCfg, err := client.WxPusherConfig(ctx)
	if err != nil {
		// Older relays do not expose the WxPusher endpoints; keep email
		// reminders working against them.
		var api *syncer.APIError
		if !errors.As(err, &api) || (api.StatusCode != 404 && api.StatusCode != 405) {
			return protocol.EmailScheduleResult{}, err
		}
		wxCfg = protocol.WxPusherConfig{}
	}
	emailActive := emailCfg.Enabled && emailCfg.Verified
	wxActive := wxCfg.Enabled && wxCfg.SPTConfigured && wxCfg.ServerReady
	if !emailActive && !wxActive {
		return protocol.EmailScheduleResult{}, nil
	}
	contentMode := protocol.EmailContentGeneric
	if (emailActive && emailCfg.ContentMode == protocol.EmailContentFull) ||
		(wxActive && wxCfg.ContentMode == protocol.EmailContentFull) {
		contentMode = protocol.EmailContentFull
	}
	baseSeq, err := a.store.SyncCursor(ctx)
	if err != nil {
		return protocol.EmailScheduleResult{}, err
	}
	return client.PutEmailReminders(ctx, protocol.EmailScheduleRequest{
		BaseSeq:   baseSeq,
		Reminders: a.EmailReminderJobs(contentMode),
	})
}
