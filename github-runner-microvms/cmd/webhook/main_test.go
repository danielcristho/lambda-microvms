package main

import "testing"

func TestValidSignature(t *testing.T) {
	body := []byte("Hello, World!")
	key := "It's a Secret to Everybody"
	sig := "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	if !validSignature(body, sig, key) {
		t.Fatal("valid signature rejected")
	}
	for _, c := range []struct{ sig, key string }{
		{sig, "other"},
		{"sha256=00", key},
		{"", key},
		{sig, ""},
	} {
		if validSignature(body, c.sig, c.key) {
			t.Errorf("accepted sig=%q key=%q", c.sig, c.key)
		}
	}
}

func TestWanted(t *testing.T) {
	var e jobEvent
	e.Action = "queued"
	e.WorkflowJob.Labels = []string{"microvm"}
	if !wanted(e) {
		t.Fatal("queued microvm job skipped")
	}
	e.Action = "completed"
	if wanted(e) {
		t.Fatal("completed job started a runner")
	}
	e.Action, e.WorkflowJob.Labels = "queued", []string{"ubuntu-latest"}
	if wanted(e) {
		t.Fatal("hosted job started a runner")
	}
}
