package accounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func TestRegisterAndLogin(t *testing.T) {
	secret := []byte("example-signing-key-for-tests-only")
	repo := &testRepository{}
	svc, err := New(repo, secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	token, expires, err := svc.Register(ctx, " Input@Example.org ", "demo-password")
	if err != nil || expires != 3600 {
		t.Fatalf("register: expiration %d, error %v", expires, err)
	}
	if repo.email != "input@example.org" || bcrypt.CompareHashAndPassword(repo.hash, []byte("demo-password")) != nil {
		t.Fatal("account was not saved with a normalized email and valid password hash")
	}
	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("cashcraft-auth"),
		jwt.WithAudience("cashcraft-api"), jwt.WithExpirationRequired())
	if err != nil || claims.Subject != "42" {
		t.Fatalf("register JWT: subject %q, error %v", claims.Subject, err)
	}
	for _, tc := range []struct {
		name, email, password string
		want                  error
	}{
		{"success", "INPUT@example.org", "demo-password", nil},
		{"wrong password", "input@example.org", "wrong-password", ErrInvalidCredentials},
		{"unknown email", "unknown@example.org", "wrong-password", ErrInvalidCredentials},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.Login(ctx, tc.email, tc.password)
			if !errors.Is(err, tc.want) {
				t.Fatalf("login: got %v, want %v", err, tc.want)
			}
		})
	}
	if _, _, err := svc.Register(ctx, "input@example.org", "demo-password"); !errors.Is(err, ErrEmailInUse) {
		t.Fatalf("duplicate registration: %v", err)
	}
}

type testRepository struct {
	email string
	hash  []byte
}

func (r *testRepository) Create(_ context.Context, email string, hash []byte) (int64, error) {
	if r.email == email {
		return 0, ErrEmailInUse
	}
	r.email, r.hash = email, hash
	return 42, nil
}

func (r *testRepository) Find(_ context.Context, email string) (int64, []byte, error) {
	if r.email != email {
		return 0, nil, ErrUserNotFound
	}
	return 42, r.hash, nil
}
