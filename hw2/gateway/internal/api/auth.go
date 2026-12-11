package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	authv1 "gateway/auth/v1"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authToken struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresIn int64  `json:"expires_in"`
}

func authHandler(rpc func(context.Context, *authv1.Credentials, ...grpc.CallOption) (*authv1.Token, error), successStatus int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req credentials
		if err := readJSON(w, r, &req); err != nil {
			writeInputError(w, err)
			return
		}

		req.Email = strings.TrimSpace(req.Email)
		if len(req.Email) > 254 || len(req.Password) < 8 || len(req.Password) > 72 {
			if successStatus == http.StatusOK {
				writeInvalidLogin(w)
			} else if len(req.Email) > 254 {
				writeError(w, http.StatusBadRequest, "email must be a valid email address")
			} else {
				writeError(w, http.StatusBadRequest, "password must be 8 to 72 bytes")
			}
			return
		}
		token, err := rpc(r.Context(), &authv1.Credentials{Email: req.Email, Password: req.Password})
		if err != nil {
			if status.Code(err) == codes.Unauthenticated {
				writeInvalidLogin(w)
				return
			}
			writeRPCError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, successStatus, authToken{Token: token.GetToken(), TokenType: "Bearer", ExpiresIn: token.GetExpiresIn()})
	}
}

func writeInvalidLogin(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "invalid email or password")
}

func requireJWT(secret []byte, next http.Handler) http.Handler {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer("cashcraft-auth"),
		jwt.WithAudience("cashcraft-api"),
		jwt.WithExpirationRequired(),
	)
	key := func(*jwt.Token) (any, error) { return secret, nil }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := r.Header.Values("Authorization")
		if len(headers) != 1 {
			writeUnauthorized(w)
			return
		}
		parts := strings.Fields(headers[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeUnauthorized(w)
			return
		}
		var claims jwt.RegisteredClaims
		if _, err := parser.ParseWithClaims(parts[1], &claims, key); err != nil {
			writeUnauthorized(w)
			return
		}
		userID, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil || userID < 1 {
			writeUnauthorized(w)
			return
		}
		// Build metadata from verified claims. Client-supplied HTTP headers never set the owner.
		ctx := metadata.AppendToOutgoingContext(r.Context(), "x-user-id", strconv.FormatInt(userID, 10))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "valid bearer token required")
}
