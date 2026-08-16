// Package auth — API key JWT authentication and authorization for the
// execution plane gateway.
//
// The gateway validates long-lived EdDSA API key JWTs issued by the control
// plane (see docs/envai-aaas-infra.md §5 and §8), checks revocation through a
// Redis denylist with a database fallback, and authorizes workspace and chat
// access against Postgres.
package auth
