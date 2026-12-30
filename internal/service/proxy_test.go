package service

import (
	"testing"

	"github.com/rom/timetracker/internal/auth"
	"github.com/rom/timetracker/internal/domain"
	"github.com/rom/timetracker/internal/store"
)

// Who a person may record time for.
//
// The picker offers exactly the set ActionProxy permits - the people the actor
// shares a project with - because a control that offers a name the service
// then refuses is a control that answers 403, which the navigation already
// learned once.

func TestThePickerOffersOnlyPeopleYouShareAProjectWith(t *testing.T) {
	f := newFixture(t)
	office, _ := officeContext(t, f)

	// A colleague on the fixture's project, and a stranger on none.
	colleague, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Colleague", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create colleague: %v", err)
	}
	if _, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Stranger", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	}); err != nil {
		t.Fatalf("create stranger: %v", err)
	}
	for _, id := range []int64{f.user.ID, colleague.ID} {
		if err := f.db.AddProjectMember(f.ctx, store.ProjectMember{
			ProjectID: f.assignment.ProjectID, UserID: id,
		}); err != nil {
			t.Fatalf("add member: %v", err)
		}
	}

	// A member of the project, which is whose reach is bounded. The fixture's
	// own user is an administrator, and an administrator's reach really is
	// everybody - the first version of this test asked as them and read the
	// right answer as a bug.
	member, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Member", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	if err := f.db.AddProjectMember(f.ctx, store.ProjectMember{
		ProjectID: f.assignment.ProjectID, UserID: member.ID,
	}); err != nil {
		t.Fatalf("add member: %v", err)
	}

	people, err := office.Colleagues(auth.WithUser(f.ctx, member))
	if err != nil {
		t.Fatalf("colleagues: %v", err)
	}

	names := map[string]bool{}
	for _, person := range people {
		names[person.DisplayName] = true
	}
	if !names["Colleague"] {
		t.Error("somebody on the same project is not offered")
	}
	if names["Stranger"] {
		t.Error("somebody on no shared project is offered, and the service " +
			"would refuse them - a control that answers 403")
	}
	// Never yourself: recording your own time is the ordinary form, and two
	// ways to do one thing is one too many.
	if names["Member"] {
		t.Error("the actor is offered as somebody to record time for")
	}
}

// An administrator may record for anybody, so they are offered everybody -
// including somebody who has not been put on a project yet, which is who a new
// colleague is on their first day.
func TestAnAdministratorIsOfferedEverybody(t *testing.T) {
	f := newFixture(t)
	office, _ := officeContext(t, f)

	if _, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Brand New", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	people, err := office.Colleagues(auth.WithUser(f.ctx, f.user))
	if err != nil {
		t.Fatalf("colleagues: %v", err)
	}
	found := false
	for _, person := range people {
		if person.DisplayName == "Brand New" {
			found = true
		}
	}
	if !found {
		t.Error("an administrator is not offered somebody who is on no project yet")
	}
}

// A deactivated colleague is not offered. Their account cannot sign in, and
// time recorded for them would be time nobody will ever see.
func TestADeactivatedColleagueIsNotOffered(t *testing.T) {
	f := newFixture(t)
	office, _ := officeContext(t, f)

	gone, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Departed", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: false,
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	for _, id := range []int64{f.user.ID, gone.ID} {
		if err := f.db.AddProjectMember(f.ctx, store.ProjectMember{
			ProjectID: f.assignment.ProjectID, UserID: id,
		}); err != nil {
			t.Fatalf("add member: %v", err)
		}
	}

	people, err := office.Colleagues(auth.WithUser(f.ctx, f.user))
	if err != nil {
		t.Fatalf("colleagues: %v", err)
	}
	for _, person := range people {
		if person.DisplayName == "Departed" {
			t.Error("a deactivated colleague is offered")
		}
	}
}

// A client records no time and has no colleagues here.
func TestAClientIsOfferedNobody(t *testing.T) {
	f := newFixture(t)
	client := clientFixture(t, f)

	people, err := client.svc.Colleagues(client.ctx)
	if err != nil {
		t.Fatalf("colleagues: %v", err)
	}
	if len(people) != 0 {
		t.Errorf("a client is offered %d people to record time for", len(people))
	}
}

// Recording for somebody you share no project with is refused, whatever a
// hand-made form says. The picker is a convenience; this is the rule.
func TestRecordingForAStrangerIsRefused(t *testing.T) {
	f := newFixture(t)
	office, _ := officeContext(t, f)

	stranger, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Stranger", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create stranger: %v", err)
	}
	member, err := f.db.CreateUser(f.ctx, domain.User{
		DisplayName: "Member", Role: domain.RoleMember,
		TimeZone: "UTC", Theme: "light", Active: true,
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}

	if _, err := office.CreateEntry(auth.WithUser(f.ctx, member), EntryInput{
		AssignmentID: f.assignment.ID, StartedAt: f.now,
		DurationSeconds: 3600, OnBehalfOf: stranger.ID,
	}); err == nil {
		t.Error("time was recorded for somebody on no shared project")
	}
}
