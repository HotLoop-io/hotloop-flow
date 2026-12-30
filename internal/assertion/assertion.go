// Package assertion verifies the signed assertion the EmberCORE dashboard puts
// in X-Embernet-Assertion on every request it proxies to an app, and turns the
// roles in it into Flow permissions.
//
// The dashboard signs with a private key it never shares. Flow holds only the
// public half, from a mounted file, so a pod that reads it can check a token
// and cannot make one. A forged header from any other pod in the cluster fails
// the signature, which is why this is a signed token and not a plain header.
//
// The signature, issuer, audience and lifetime checks are HotLoop's shared
// package assertion, the same code Gateway and Cascade check with. What stays
// here is Flow's: a token must name a subject, and the roles in it become Flow
// permissions.
//
// The token is ES256 (ECDSA on P-256 with SHA-256, the signature as r then s,
// 64 bytes) and carries an issuer, an audience of "<tenant>/<release>", a
// subject (the person's email), roles, and a lifetime of about a minute. The
// dashboard mints a fresh one per request, so nothing here keeps state: a role
// changed in the dashboard lands on the next request, and there is nothing to
// revoke.
package assertion

import (
	shared "github.com/HotLoop-io/hotloop/assertion"
)

// DefaultHeader is the request header the dashboard sets.
const DefaultHeader = shared.DefaultHeader

// DefaultIssuer is the iss claim the dashboard signs.
const DefaultIssuer = shared.DefaultIssuer

// ErrRefused is every way a token is refused. Callers learn nothing more, and
// neither does whoever sent it.
var ErrRefused = shared.ErrRefused

// Claims is what a verified assertion says.
type Claims struct {
	Subject string
	Email   string
	Tenant  string
	Roles   []string
}

// Verifier checks assertions against one public key, one issuer and one
// audience.
type Verifier struct {
	core *shared.Verifier
}

// New is a Verifier for the PKIX PEM public key in pemBytes. The audience is
// required: a token made for one app must open no other, even though every app
// holds the same public key.
func New(pemBytes []byte, issuer, audience string) (*Verifier, error) {
	core, err := shared.New(pemBytes, issuer, audience)
	if err != nil {
		return nil, err
	}
	return &Verifier{core: core}, nil
}

// Load is New with the key read from a file.
func Load(path, issuer, audience string) (*Verifier, error) {
	core, err := shared.Load(path, issuer, audience)
	if err != nil {
		return nil, err
	}
	return &Verifier{core: core}, nil
}

// Verify checks token and returns its claims. It refuses what the shared check
// refuses (anything but ES256, a bad signature, no expiry, an expired or not
// yet valid token, another issuer or audience) and a token with no subject.
func (v *Verifier) Verify(token string) (*Claims, error) {
	if v == nil || v.core == nil {
		return nil, ErrRefused
	}
	c, err := v.core.Verify(token)
	if err != nil {
		return nil, ErrRefused
	}
	if c.Subject == "" {
		return nil, ErrRefused
	}
	return &Claims{Subject: c.Subject, Email: c.Email, Tenant: c.Tenant, Roles: c.RoleList()}, nil
}

// The two roles the dashboard's role map gives a Flow instance: "*" is full
// access, "read" is read-only. They are the words the Node-RED kind uses, so
// one tenant map reads the same for both.
const (
	RoleFull = "*"
	RoleRead = "read"
)

// ReadOnlyPermissions are what "read" holds: look at the flows, the node
// palette, the settings and the status, and change nothing. Not the deployment
// log, which says who deployed what, and not injecting a message.
var ReadOnlyPermissions = []string{"flows.read", "nodes.read", "settings.read", "status.read"}

// Permissions turns roles into Flow permissions. "*" wins over "read". A role
// that is neither is ignored, and none at all is ok == false: the person gets
// no access rather than a guess.
func Permissions(roles []string) (perms []string, ok bool) {
	read := false
	for _, r := range roles {
		switch r {
		case RoleFull:
			return []string{"*"}, true
		case RoleRead:
			read = true
		}
	}
	if read {
		return append([]string(nil), ReadOnlyPermissions...), true
	}
	return nil, false
}
