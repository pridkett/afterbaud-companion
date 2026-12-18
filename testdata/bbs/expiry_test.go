package bbs

import (
	"strings"
	"testing"
	"time"

	"github.com/pridkett/afterbaud/internal/door"
	"github.com/pridkett/afterbaud/internal/store"
	"github.com/pridkett/bbs-common/doorctx"
)

// A helper can outlive its play credential. Supply the same digest with
// an elapsed deadline between consent and the next poll, without waiting
// for the independently renewed helper lease.
func TestSharedGrantExpiry(t *testing.T) {
	app, db, user, _ := communicationFixture(t)
	ctx := t.Context()
	app.options.Doors = []door.Definition{{ID: "exultimate", Name: "Exultimate", MCP: true}}
	key := store.DoorCredential{
		Digest: strings.Repeat("c", 64), Name: "helper", World: "exultimate", Play: true,
		AuthVersion: user.AuthVersion, Expires: time.Now().Add(time.Hour),
	}
	if err := db.AddDoorCredential(ctx, actor(user), key); err != nil {
		t.Fatal(err)
	}
	id, err := app.agentIdentity(ctx, user.ID, key.Digest, app.MCPDoors())
	if err != nil {
		t.Fatal(err)
	}
	lease, err := app.RegisterCompanion(id, CompanionRegistration{Version: 1, Name: "Guide"})
	if err != nil {
		t.Fatal(err)
	}
	term := app.newCompanionTerminal(ctx, user.ID, key.World)
	defer app.releaseCompanionTerminal(term)
	call := func(req doorctx.CompanionRequest) doorctx.CompanionResponse {
		return app.companionRequest(ctx, term, req)
	}
	invite := call(doorctx.CompanionRequest{Op: "invite", InstanceID: lease.InstanceID}).Invite
	task := doorctx.CompanionRequest{
		Op: "task", Invite: invite,
		Task:    &doorctx.CompanionTask{Operation: "walk", Handle: "one_use_handle_0001"},
		Context: &doorctx.CompanionScene{Panel: "world", Objects: []doorctx.CompanionObject{{Name: "stone"}}},
	}
	q := call(task)
	poll := doorctx.CompanionRequest{Op: "poll", Invite: invite, QuestionID: q.QuestionID}
	if q.Status != "pending" || call(poll).Error != "" {
		t.Fatal("missing live task")
	}
	key.Expires = time.Now().Add(-time.Second)
	app.store = expiredCredentialFixture{Store: db, entry: key}
	if call(poll).Error == "" || call(task).Error == "" {
		t.Fatal("expired play grant survived")
	}
}
