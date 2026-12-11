package auth

import (
	"context"
	"net/http"
	"testing"
)

func TestForwardedBearerBoundToAuthenticatedAttribution(t *testing.T) {
	identity := Identity{ProjectID: "project", KeyID: "key", TokenHash: "hash"}
	source := withForwardedCredential(WithIdentity(context.Background(), identity), identity, "secret")
	for _, destination := range []context.Context{source, CopyReauthorization(source, context.Background())} {
		if got := ForwardedBearer(destination, "project", "key"); got != "secret" {
			t.Fatalf("matching credential missing")
		}
		for _, scope := range [][2]string{{"foreign", "key"}, {"project", "foreign"}} {
			if ForwardedBearer(destination, scope[0], scope[1]) != "" {
				t.Fatal("foreign credential exposed")
			}
		}
		for _, changed := range []Identity{{ProjectID: "foreign", KeyID: "key", TokenHash: "hash"}, {ProjectID: "project", KeyID: "foreign", TokenHash: "hash"}, {ProjectID: "project", KeyID: "key", TokenHash: "other"}} {
			if ForwardedBearer(WithIdentity(destination, changed), "project", "key") != "" {
				t.Fatal("replaced identity reused credential")
			}
		}
	}
	for _, empty := range []context.Context{context.Background(), WithIdentity(context.Background(), identity), withForwardedCredential(context.Background(), identity, "secret")} {
		if ForwardedBearer(empty, "project", "key") != "" {
			t.Fatal("unauthenticated credential exposed")
		}
	}
}

func TestAuthenticatedMiddlewareForwardsOnlyItsVerifiedCredential(t *testing.T) {
	for _, authenticateOnly := range []bool{false, true} {
		f := newFixture(t, nil)
		token := f.token()
		f.expectActiveKey(token)
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			copied := CopyReauthorization(r.Context(), context.Background())
			if ForwardedBearer(copied, testProjectID(), testKeyID()) != token {
				t.Error("verified initiating credential not forwarded")
			}
			if ForwardedBearer(copied, "foreign", testKeyID()) != "" {
				t.Error("credential crossed project")
			}
			w.WriteHeader(http.StatusNoContent)
		})
		f.handler = f.mw.Wrap(next)
		if authenticateOnly {
			f.handler = f.mw.WrapAuthenticate(next)
		}
		if f.post(token, "").Code != http.StatusNoContent {
			t.Fatal("authenticated route failed")
		}
		f.expectMet()
	}
}
