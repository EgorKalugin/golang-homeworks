package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInvalidEmail       = errors.New("email must be a valid email address")
	ErrInvalidPassword    = errors.New("password must be 8 to 72 bytes")
	ErrEmailInUse         = errors.New("email is already registered")
	ErrUserNotFound       = errors.New("user not found")
)

type Repository interface {
	Create(ctx context.Context, email string, passwordHash []byte) (int64, error)
	Find(ctx context.Context, email string) (int64, []byte, error)
}

type Service struct {
	users     Repository
	secret    []byte
	ttl       time.Duration
	dummyHash []byte
	hashSlots chan struct{}
}

func New(users Repository, secret []byte, ttl time.Duration) (*Service, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}
	if ttl < time.Second || ttl%time.Second != 0 {
		return nil, errors.New("JWT_TTL must be a positive whole number of seconds")
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte("unused password"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Service{
		users: users, secret: secret, ttl: ttl, dummyHash: dummyHash,
		hashSlots: make(chan struct{}, 8),
	}, nil
}

func (s *Service) Register(ctx context.Context, rawEmail, password string) (string, int64, error) {
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return "", 0, err
	}
	if !validPassword(password) {
		return "", 0, ErrInvalidPassword
	}
	hash, err := s.hashPassword(ctx, password)
	if err != nil {
		return "", 0, err
	}
	id, err := s.users.Create(ctx, email, hash)
	if err != nil {
		return "", 0, err
	}
	return s.issueToken(id)
}

func (s *Service) hashPassword(ctx context.Context, password string) ([]byte, error) {
	if err := s.acquireHashSlot(ctx); err != nil {
		return nil, err
	}
	defer func() { <-s.hashSlots }()
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

func (s *Service) Login(ctx context.Context, rawEmail, password string) (string, int64, error) {
	email, err := normalizeEmail(rawEmail)
	if err != nil || !validPassword(password) {
		return "", 0, ErrInvalidCredentials
	}
	id, hash, err := s.users.Find(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		// Perform the same password comparison for registered and unknown accounts.
		hash = s.dummyHash
	} else if err != nil {
		return "", 0, err
	}

	if slotErr := s.acquireHashSlot(ctx); slotErr != nil {
		return "", 0, slotErr
	}
	compareErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	<-s.hashSlots
	if err != nil || compareErr != nil {
		return "", 0, ErrInvalidCredentials
	}
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	return s.issueToken(id)
}

func (s *Service) acquireHashSlot(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s.hashSlots <- struct{}{}:
		return nil
	}
}

func (s *Service) issueToken(id int64) (string, int64, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Issuer: "cashcraft-auth", Subject: strconv.FormatInt(id, 10),
		Audience: jwt.ClaimStrings{"cashcraft-api"},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", 0, fmt.Errorf("sign JWT: %w", err)
	}
	return token, int64(s.ttl / time.Second), nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if len(email) > 254 {
		return "", ErrInvalidEmail
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return "", ErrInvalidEmail
	}
	return email, nil
}

func validPassword(password string) bool {
	return len(password) >= 8 && len(password) <= 72
}
