package main

import (
	"encoding/base64"
	"testing"
)

func TestAuthorized(t *testing.T) {
	password = "s3cret"
	basic := func(s string) string { return "Basic " + base64.StdEncoding.EncodeToString([]byte(s)) }
	for header, want := range map[string]bool{
		basic("me:s3cret"):  true,
		basic(":s3cret"):    true,
		basic("me:wrong"):   false,
		basic("me:s3cret!"): false,
		basic("s3cret"):     false, // no colon: the whole value is the user name
		"":                  false,
		"Bearer s3cret":     false,
	} {
		if got := authorized(header); got != want {
			t.Errorf("authorized(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestSplitCookies(t *testing.T) {
	id, rest := splitCookies([]string{"access-token=abc", "mvm=microvm-1", "theme=dark"})
	if id != "microvm-1" || len(rest) != 2 || rest[0] != "access-token=abc" || rest[1] != "theme=dark" {
		t.Errorf("got %q %q", id, rest)
	}
}
