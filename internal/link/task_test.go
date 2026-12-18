package link

import (
	"afterbaud-companion/internal/model"
	"testing"
)

func TestSingleTask(t *testing.T) {
	task := proposal{Operation: "pickup", Handle: "temporary_opaque_id"}
	q := question{Kind: "task", Mode: "once", Task: &task, Text: "pickup", Scene: model.Scene{Objects: []model.Object{{Name: "coin"}}}}
	if !q.supported() {
		t.Fatal("valid proposal rejected")
	}
	for _, change := range []func(*question){
		func(x *question) { x.Kind = "question"; x.Mode = "tips" },
		func(x *question) { x.Text = "walk" },
		func(x *question) { x.Task = nil },
		func(x *question) { x.Task = &proposal{Operation: "trade", Handle: task.Handle}; x.Text = "trade" },
		func(x *question) { x.Scene.Panel = "private" },
		func(x *question) { x.Scene.Objects = nil },
		func(x *question) { x.Task = &proposal{Operation: "pickup", Handle: "1"} },
	} {
		bad := q
		change(&bad)
		if bad.supported() {
			t.Fatal("accepted changed proposal")
		}
	}
	tip := question{Kind: "question", Mode: "tips", Text: "YES"}
	if !tip.supported() {
		t.Fatal("lost ordinary question")
	}
	if err := new(Board).deliver(t.Context(), leaseRef{}, tip, "YES", true); err != errDeclined {
		t.Fatal("tip became task")
	}
}
