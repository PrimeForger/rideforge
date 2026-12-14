// Package firebase implements Google's supported token verification contract.
package firebase

import (
	"context"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/appcheck"
	"firebase.google.com/go/v4/auth"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
)

type Verifier struct {
	client *auth.Client
	issuer string
}

func New(ctx context.Context, project string) (*Verifier, *firebase.App, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: project})
	if err != nil {
		return nil, nil, err
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, nil, err
	}
	return &Verifier{client: client, issuer: "https://securetoken.google.com/" + project}, app, nil
}
func (v *Verifier) Verify(ctx context.Context, raw string) (ports.VerifiedIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	token, err := v.client.VerifyIDToken(ctx, raw)
	return v.convert(token, err)
}
func (v *Verifier) VerifyCurrent(ctx context.Context, raw string) (ports.VerifiedIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	token, err := v.client.VerifyIDTokenAndCheckRevoked(ctx, raw)
	return v.convert(token, err)
}
func (v *Verifier) convert(t *auth.Token, err error) (ports.VerifiedIdentity, error) {
	if err != nil {
		if auth.IsIDTokenInvalid(err) || auth.IsUserDisabled(err) || auth.IsUserNotFound(err) {
			return ports.VerifiedIdentity{}, ports.ErrUnauthenticated
		}
		return ports.VerifiedIdentity{}, ports.ErrIdentityUnavailable
	}
	if t == nil || t.UID == "" || t.Subject != t.UID || t.Issuer != v.issuer || t.Firebase.Tenant != "" || t.Firebase.SignInProvider != "phone" || t.AuthTime <= 0 || t.AuthTime > t.IssuedAt || t.AuthTime > time.Now().Unix() || t.Expires <= time.Now().Unix() {
		return ports.VerifiedIdentity{}, ports.ErrUnauthenticated
	}
	return ports.VerifiedIdentity{Issuer: t.Issuer, Subject: t.UID, ExpiresAt: time.Unix(t.Expires, 0), AuthenticatedAt: time.Unix(t.AuthTime, 0)}, nil
}

// AppCheck uses the SDK's supported key caching and signature verification.
// The SDK VerifyToken method has no context parameter; initialize once at bootstrap.
type AppCheck struct {
	client        *appcheck.Client
	projectNumber string
}

func NewAppCheck(ctx context.Context, projectNumber string) (*AppCheck, error) {
	// The SDK App Check client compares its configured project value with the
	// numeric App Check audience. Authentication continues using the textual ID.
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectNumber})
	if err != nil {
		return nil, err
	}
	return newAppCheckFromSDK(ctx, app, projectNumber)
}

func newAppCheckFromSDK(ctx context.Context, app *firebase.App, projectNumber string) (*AppCheck, error) {
	c, err := app.AppCheck(ctx)
	if err != nil {
		return nil, err
	}
	return &AppCheck{client: c, projectNumber: projectNumber}, nil
}
func (a *AppCheck) VerifyApp(ctx context.Context, raw string) error {
	if ctx.Err() != nil {
		return ports.ErrIdentityUnavailable
	}
	if len(raw) == 0 || len(raw) > 8192 {
		return ports.ErrUnauthenticated
	}
	decoded, err := a.client.VerifyToken(raw)
	if err != nil {
		return ports.ErrUnauthenticated
	}
	if decoded.Issuer != "https://firebaseappcheck.googleapis.com/"+a.projectNumber || !decoded.ExpiresAt.After(time.Now()) {
		return ports.ErrUnauthenticated
	}
	return nil
}
