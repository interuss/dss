package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/interuss/dss/pkg/api"
	"github.com/interuss/dss/pkg/auth/claims"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/logging"
	"github.com/interuss/stacktrace"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v4"
	"go.uber.org/zap"
)

// KeyResolver abstracts resolving keys.
type KeyResolver interface {
	// ResolveKeys returns public keys (*rsa.PublicKey, *ecdsa.PublicKey or ed25519.PublicKey).
	ResolveKeys(context.Context) ([]any, error)
}

type fromMemoryKeyResolver struct {
	Keys []any
}

// ResolveKeys returns the set of keys provided to the fromMemoryKeyResolver.
func (r *fromMemoryKeyResolver) ResolveKeys(context.Context) ([]any, error) {
	return r.Keys, nil
}

// FromFileKeyResolver resolves keys from 'KeyFile'.
type FromFileKeyResolver struct {
	KeyFiles []string
	keys     []any
}

// ResolveKeys resolves public keys from files for verifying JWTs.
func (r *FromFileKeyResolver) ResolveKeys(context.Context) ([]any, error) {
	if r.keys != nil {
		return r.keys, nil
	}

	for _, f := range r.KeyFiles {
		bytes, err := os.ReadFile(f)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Error reading key file")
		}
		pub, _ := pem.Decode(bytes)
		if pub == nil {
			return nil, stacktrace.NewError("Failed to decode key file")
		}
		parsedKey, err := x509.ParsePKIXPublicKey(pub.Bytes)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Error parsing key as x509 public key")
		}
		switch parsedKey.(type) {
		case *rsa.PublicKey, *ecdsa.PublicKey, ed25519.PublicKey:
			r.keys = append(r.keys, parsedKey)
		default:
			return nil, stacktrace.NewError("Unsupported public key type %T in %s", parsedKey, f)
		}
	}
	return r.keys, nil
}

// JWKSResolver resolves the key(s) with ID 'KeyID' from 'Endpoint' serving
// JWK sets.
type JWKSResolver struct {
	Endpoint *url.URL
	// If empty, will use all the keys provided by the jwks Endpoint.
	KeyIDs []string
}

// ResolveKeys resolves public keys from a JWKS endpoint for verifying JWTs.
func (r *JWKSResolver) ResolveKeys(ctx context.Context) ([]any, error) {
	req := http.Request{
		Method: http.MethodGet,
		URL:    r.Endpoint,
	}

	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		return nil, stacktrace.PropagateWithCode(err, dsserr.Unavailable, "Error retrieving JWKS at %s", req.URL)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return nil, stacktrace.NewErrorWithCode(dsserr.Unavailable, "Error retrieving JWKS at %s: status %d", req.URL, resp.StatusCode)
	}

	jwks := jose.JSONWebKeySet{}
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return nil, stacktrace.PropagateWithCode(err, dsserr.Unavailable, "Error decoding JWKS")
	}

	var keys []any
	var webKeys []jose.JSONWebKey
	if len(r.KeyIDs) == 0 {
		webKeys = jwks.Keys
	}
	for _, kid := range r.KeyIDs {
		// jwks.Key returns a slice of keys.
		jkeys := jwks.Key(kid)
		if len(jkeys) == 0 {
			return nil, stacktrace.NewError("Failed to resolve key(s) for ID: %s", kid)
		}
		webKeys = append(webKeys, jkeys...)
	}
	for _, w := range webKeys {
		keys = append(keys, w.Key)
	}
	return keys, nil
}

// Authorizer authorizes incoming requests.
type Authorizer struct {
	logger            *zap.Logger
	keys              []any
	keyGuard          sync.RWMutex
	acceptedAudiences []string
}

// Configuration bundles up creation-time parameters for an Authorizer instance.
type Configuration struct {
	KeyResolver        KeyResolver   // Used to initialize and periodically refresh keys.
	KeyRefreshInterval time.Duration // Keys are refreshed on this cadence.
	KeyTTL             time.Duration // Maximum age of the cached keys before a failing refresh becomes fatal.
	AcceptedAudiences  []string      // AcceptedAudiences enforces the aud keyClaim on the jwt. An empty string allows no aud keyClaim.
}

// NewAuthorizer returns an Authorizer instance using values from configuration.
func NewAuthorizer(ctx context.Context, configuration Configuration) (*Authorizer, error) {
	logger := logging.WithValuesFromContext(ctx, logging.Logger)

	keys, err := configuration.KeyResolver.ResolveKeys(ctx)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to resolve keys")
	}

	authorizer := &Authorizer{
		acceptedAudiences: configuration.AcceptedAudiences,
		logger:            logger,
		keys:              keys,
	}

	go func() {
		ticker := time.NewTicker(configuration.KeyRefreshInterval)
		defer ticker.Stop()

		lastSuccess := time.Now()

		for {
			select {
			case <-ticker.C:
				refreshCtx, cancel := context.WithTimeout(ctx, configuration.KeyRefreshInterval)
				keys, err := configuration.KeyResolver.ResolveKeys(refreshCtx)
				cancel()
				if err != nil {
					if stacktrace.GetCode(err) != dsserr.Unavailable || time.Since(lastSuccess) >= configuration.KeyTTL {
						logger.Panic("failed to refresh key", zap.Error(err))
					} else {
						logger.Error("failed to refresh key, using cached keys", zap.Error(err))
					}
					continue
				}

				lastSuccess = time.Now()
				authorizer.setKeys(keys)
			case <-ctx.Done():
				logger.Warn("finalizing key refresh worker", zap.Error(ctx.Err()))
				return
			}
		}
	}()

	return authorizer, nil
}

func (a *Authorizer) setKeys(keys []any) {
	a.keyGuard.Lock()
	a.keys = keys
	a.keyGuard.Unlock()
}

// TokenMiddleware decodes the authentication token and passes the claims to the authorizer and to the context for logging.
func (a *Authorizer) TokenMiddleware(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		claimsValue, err := a.extractClaims(r)
		if err != nil {
			ctx = claims.NewContextFromError(ctx, err)
		} else {
			ctx = claims.NewContext(ctx, claimsValue)
		}

		handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Authorize extracts and verifies bearer tokens from a http.Request after it was validated by the TokenMiddleware.
func (a *Authorizer) Authorize(_ http.ResponseWriter, r *http.Request, authOptions []api.AuthorizationOption) api.AuthorizationResult {
	keyClaims, err := claims.FromContext(r.Context())
	if err != nil {
		return api.AuthorizationResult{Error: stacktrace.Propagate(err, "Error retrieving claims from context")}
	}

	validAudience := false

	for _, audience := range a.acceptedAudiences {

		if keyClaims.VerifyAudience(audience, true) {
			validAudience = true
			break
		}

	}

	if !validAudience {
		return api.AuthorizationResult{Error: stacktrace.NewErrorWithCode(dsserr.Unauthenticated, "Invalid access token audience: %v", keyClaims.Audience)}
	}

	if pass, missing := validateScopes(authOptions, keyClaims.Scopes); !pass {
		return api.AuthorizationResult{Error: stacktrace.NewErrorWithCode(dsserr.PermissionDenied,
			"Access token missing scopes (%v) while expecting %v and got %v",
			missing, describeAuthorizationExpectations(authOptions), strings.Join(keyClaims.Scopes.ToStringSlice(), ", "))}
	}

	return api.AuthorizationResult{
		ClientID: &keyClaims.Subject,
		Scopes:   keyClaims.Scopes.ToStringSlice(),
	}
}

func (a *Authorizer) extractClaims(r *http.Request) (claims.Claims, error) {
	tknStr, ok := getToken(r)
	if !ok {
		return claims.Claims{}, stacktrace.NewErrorWithCode(dsserr.Unauthenticated, "Missing access token")
	}

	a.keyGuard.RLock()
	keys := a.keys
	a.keyGuard.RUnlock()
	validated := false
	var err error
	var keyClaims claims.Claims

	for _, key := range keys {
		keyClaims = claims.Claims{}
		key := key
		_, err = jwt.ParseWithClaims(tknStr, &keyClaims, func(token *jwt.Token) (any, error) {
			return key, nil
		})
		if err == nil {
			validated = true
			break
		}
	}

	if !validated {
		if err == nil { // If we have no keys, errs may be nil
			err = stacktrace.NewErrorWithCode(dsserr.Unauthenticated, "No keys to validate against")
		}
		return claims.Claims{}, stacktrace.PropagateWithCode(err, dsserr.Unauthenticated, "Access token validation failed")
	}

	return keyClaims, nil
}

func HasScope(scopes []string, requiredScope api.RequiredScope) bool {
	return slices.Contains(scopes, string(requiredScope))
}

// describeAuthorizationExpectations builds a human-readable string describing the expectations of the authorization options.
func describeAuthorizationExpectations(authOptions []api.AuthorizationOption) string {
	if len(authOptions) == 0 {
		return "no expectation"
	}

	var expectations []string
	for _, authOption := range authOptions {
		var authOptionExpectations []string
		for scheme, scopes := range authOption {

			scopesStr := make([]string, len(scopes))
			for scopeIdx, scope := range scopes {
				scopesStr[scopeIdx] = string(scope)
			}

			schemeExpectation := fmt.Sprintf("%s: (%s)", scheme, strings.Join(scopesStr, " AND "))
			authOptionExpectations = append(authOptionExpectations, schemeExpectation)
		}

		authOptionExpectation := fmt.Sprintf("[%s]", strings.Join(authOptionExpectations, " AND "))
		expectations = append(expectations, authOptionExpectation)
	}
	return strings.Join(expectations, " OR ")
}

// validateScopes matches scopes against a set of authorization options. Validation against a single one of those is
// enough for the validation to succeed. Returns true if it succeeds, or returns false and a string describing the
// missing scopes if it fails. Empty authorization options means that the validation passes.
func validateScopes(authOptions []api.AuthorizationOption, clientScopes claims.ScopeSet) (bool, string) {
	if len(authOptions) == 0 {
		return true, ""
	}

	var validationFailures []string
	for authOptionIdx, authOption := range authOptions {
		var reqScopes []string
		for _, scopes := range authOption {
			scopesStr := make([]string, len(scopes))
			for scopeIdx, scope := range scopes {
				scopesStr[scopeIdx] = string(scope)
			}
			reqScopes = append(reqScopes, scopesStr...)
		}

		if pass, missing := clientScopes.ValidateRequiredScopes(reqScopes); !pass {
			validationFailures = append(validationFailures,
				fmt.Sprintf("AuthOption[%d]: %v", authOptionIdx, strings.Join(missing, ", ")))
		} else {
			return true, ""
		}
	}

	return false, strings.Join(validationFailures, " ; ")
}

func getToken(r *http.Request) (string, bool) {
	authHeader := r.Header.Get("authorization")
	if len(authHeader) < 7 || strings.ToLower(authHeader[0:7]) != "bearer " {
		return "", false
	}
	return authHeader[7:], true
}
