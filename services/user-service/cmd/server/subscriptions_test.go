package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestSubscriptions_ChannelNamesWithSpecialCharacters(t *testing.T) {
	r := newRouter(newTestDB(t))
	if rr := call(r, "POST", "/auth/signup", `{"username":"ann","email":"ann@example.com","password":"secret1"}`, ""); rr.Code != 201 {
		t.Fatalf("signup: got %d %s", rr.Code, rr.Body)
	}
	ann := token(t, 1, "user")
	for _, name := range []string{"Code Master", "AC/DC", "100%", "what?", "a+b", "C#", "မြန်မာ"} {
		path := "/users/1/subscriptions/" + url.PathEscape(name)
		subscribed := func() bool {
			return strings.Contains(call(r, "GET", path, "", ann).Body.String(), `"subscribed":true`)
		}
		runSteps(t, r, []step{
			{"subscribe", "POST", "/users/1/subscriptions", `{"channel_name":"` + name + `"}`, ann, 201},
			{"subscribe again", "POST", "/users/1/subscriptions", `{"channel_name":"` + name + `"}`, ann, 409},
		})
		if !subscribed() {
			t.Errorf("%s: not subscribed after subscribing", name)
		}
		runSteps(t, r, []step{
			{"unsubscribe", "DELETE", path, "", ann, 204},
			{"unsubscribe again", "DELETE", path, "", ann, 404},
		})
		if subscribed() {
			t.Errorf("%s: still subscribed after unsubscribing", name)
		}
	}
}
