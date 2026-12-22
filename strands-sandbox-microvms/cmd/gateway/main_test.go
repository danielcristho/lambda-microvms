package main

import (
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestLoginAndAuthorized(t *testing.T) {
	password = "s3cret"
	post := func(body string, b64 bool) *events.LambdaFunctionURLStreamingResponse {
		if b64 {
			body = base64.StdEncoding.EncodeToString([]byte(body))
		}
		return login(events.LambdaFunctionURLRequest{Body: body, IsBase64Encoded: b64})
	}
	if r := post("password=wrong", false); r.StatusCode != http.StatusUnauthorized || len(r.Cookies) != 0 {
		t.Fatalf("wrong password: %d %v", r.StatusCode, r.Cookies)
	}
	r := post("password=s3cret", true)
	if r.StatusCode != http.StatusSeeOther || len(r.Cookies) != 1 {
		t.Fatalf("right password: %d %v", r.StatusCode, r.Cookies)
	}
	_, auth, _ := splitCookies([]string{r.Cookies[0][:len("auth=")+64]})
	if !authorized(auth) {
		t.Error("cookie from login not accepted")
	}
	for _, bad := range []string{"", "s3cret", auth[:63], auth + "0"} {
		if authorized(bad) {
			t.Errorf("authorized(%q) = true", bad)
		}
	}
}

func TestSplitCookies(t *testing.T) {
	id, auth, rest := splitCookies([]string{"access-token=abc", "mvm=microvm-1", "auth=x", "theme=dark"})
	if id != "microvm-1" || auth != "x" || len(rest) != 2 || rest[0] != "access-token=abc" || rest[1] != "theme=dark" {
		t.Errorf("got %q %q %q", id, auth, rest)
	}
}
