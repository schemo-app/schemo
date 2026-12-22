package request

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aws/smithy-go/aws-http-auth/credentials"
	"github.com/aws/smithy-go/aws-http-auth/sigv4"
	v4 "github.com/aws/smithy-go/aws-http-auth/v4"
	"github.com/golang-jwt/jwt/v5"

	"schemo/internal/domain"
)

// jwtBearer mints the token here; no absorb, since a signature is not something to edit.
func jwtBearer(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	secret := auth.Answer("secret")
	if secret == "" {
		return domain.AuthOutput{}, nil
	}

	key, method, err := signingKey(auth)
	if err != nil {
		return domain.AuthOutput{}, err
	}

	claims, err := jwtClaims(auth.Answer("payload"))
	if err != nil {
		return domain.AuthOutput{}, fmt.Errorf("reading the claims of a JWT: %w", err)
	}
	// The two claims a token needs to be accepted and to expire, added only where the user left them
	// out: a call that wants its own `exp`, or none at all, has said so by writing one.
	minted := time.Now()
	if _, given := claims["iat"]; !given {
		claims["iat"] = minted.Unix()
	}
	if _, given := claims["exp"]; !given {
		if expires := expiresIn(auth.OrDefault("expiresIn")); expires > 0 {
			claims["exp"] = minted.Add(expires).Unix()
		}
	}

	token := jwt.NewWithClaims(method, claims)
	if err := setJOSEHeader(token, auth.Answer("joseHeader")); err != nil {
		return domain.AuthOutput{}, err
	}
	signed, err := token.SignedString(key)
	if err != nil {
		return domain.AuthOutput{}, fmt.Errorf("signing a JWT: %w", err)
	}
	return carry(auth, signed), nil
}

// jwtClaims reads the payload with its numbers as written: an id may be longer than a float holds.
func jwtClaims(payload string) (jwt.MapClaims, error) {
	claims := jwt.MapClaims{}
	if strings.TrimSpace(payload) == "" {
		return claims, nil
	}
	if !json.Valid([]byte(payload)) {
		return nil, json.Unmarshal([]byte(payload), &claims)
	}
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&claims); err != nil {
		return nil, err
	}
	if claims == nil {
		return nil, errors.New("the payload must be a JSON object")
	}
	return claims, nil
}

// signingKey is the key and method for the algorithm: HMAC uses the secret's bytes, RSA a parsed key.
func signingKey(auth domain.Auth) (any, jwt.SigningMethod, error) {
	algorithm := auth.OrDefault("algorithm")
	if !offersOption(auth.Type, "algorithm", algorithm) {
		return nil, nil, fmt.Errorf("signing a JWT with %q: %w", algorithm, domain.ErrNotAllowed)
	}
	method := jwt.GetSigningMethod(algorithm)

	secret := []byte(auth.Answer("secret"))
	if auth.OrDefault("secretEncoding") == encodingBase64 {
		decoded, err := base64.StdEncoding.DecodeString(string(secret))
		if err != nil {
			return nil, nil, fmt.Errorf("reading a base64 secret: %w", err)
		}
		secret = decoded
	}

	switch method.(type) {
	case *jwt.SigningMethodHMAC:
		return secret, method, nil
	case *jwt.SigningMethodRSA:
		key, err := jwt.ParseRSAPrivateKeyFromPEM(secret)
		if err != nil {
			return nil, nil, fmt.Errorf("reading an RSA secret: %w", err)
		}
		return key, method, nil
	}
	return nil, nil, fmt.Errorf("signing a JWT with %q: %w", algorithm, domain.ErrNotAllowed)
}

// joseHeaderKeys is what a JOSE header may carry. `alg` is not here on purpose: it
// comes from the algorithm, and a header that said otherwise would describe a token nobody signed.
var joseHeaderKeys = []string{"kid", "typ", "cty", "x5t", "x5u", "jku"}

func setJOSEHeader(token *jwt.Token, raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var written map[string]any
	if err := json.Unmarshal([]byte(raw), &written); err != nil {
		return fmt.Errorf("reading a JOSE header: %w", err)
	}
	for _, key := range joseHeaderKeys {
		if value, ok := written[key]; ok {
			token.Header[key] = value
		}
	}
	return nil
}

// expiresIn is how long a token is good for. A number that is not one, and the zero that means
// "a token with no expiry", both come to nothing.
func expiresIn(raw string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// awsSignature signs the whole request in place; no absorb, since an edited signature signs nothing sent.
func awsSignature(auth domain.Auth, req domain.AuthRequest) (domain.AuthOutput, error) {
	accessKey := strings.TrimSpace(auth.Answer("accessKeyId"))
	secretKey := auth.Answer("secretAccessKey")
	service := strings.TrimSpace(auth.OrDefault("service"))
	region := strings.TrimSpace(auth.OrDefault("region"))
	// A signature over a service nobody named is a request the server refuses, and one the window
	// would have drawn as if it worked. Nothing is the honest answer to a half-filled scheme.
	if accessKey == "" || secretKey == "" || service == "" || region == "" {
		return domain.AuthOutput{}, nil
	}

	signable, err := http.NewRequest(req.Method, wireAddress(req.URL), seekable{bytes.NewReader(req.Body)})
	if err != nil {
		return domain.AuthOutput{}, fmt.Errorf("building the request to sign: %w", err)
	}
	for _, pair := range req.Headers {
		signable.Header.Add(pair.Name, pair.Value)
	}

	if host := signable.Header.Get("Host"); host != "" {
		signable.Host = host
	}
	payload := writtenPayloadHash(signable.Header.Get(payloadHashHeader))

	// What the request already carried is not the signature's to report: only the headers the signer
	// added are what this scheme puts on the wire.
	before := map[string]bool{}
	for name := range signable.Header {
		before[name] = true
	}

	err = sigv4.New().SignRequest(&sigv4.SignRequestInput{
		Request: signable,
		Credentials: credentials.Credentials{
			AccessKeyID:     accessKey,
			SecretAccessKey: secretKey,
			SessionToken:    auth.Answer("sessionToken"),
		},
		PayloadHash: payload,
		Service:     service,
		Region:      region,
	}, func(options *v4.SignerOptions) {
		// S3 refuses a request without the hash of its body, and signs the path as it is sent.
		options.AddPayloadHashHeader = true
		options.DisableDoublePathEscape = service == "s3"
	})
	if err != nil {
		return domain.AuthOutput{}, fmt.Errorf("signing a request for AWS: %w", err)
	}

	out := domain.AuthOutput{}
	for name, values := range signable.Header {
		if before[name] {
			continue
		}
		for _, value := range values {
			out.Headers = append(out.Headers, domain.HeaderPair{Name: name, Value: value})
		}
	}
	return out, nil
}

const payloadHashHeader = "X-Amz-Content-Sha256"

// writtenPayloadHash is the hash a request already names for its body, which the signature must cover. Nil
// leaves the body to be hashed.
func writtenPayloadHash(written string) []byte {
	if written == string(v4.UnsignedPayload()) {
		return v4.UnsignedPayload()
	}
	hash, err := hex.DecodeString(written)
	if err != nil || len(hash) != sha256.Size {
		return nil
	}
	return hash
}

var (
	signedWith  = regexp.MustCompile(`Credential=[^/]*/`)
	signatureOf = regexp.MustCompile(`Signature=[0-9a-f]+`)
)

// storedSignature keeps what a signature covered, which is what a refusal is looked into with, and hides
// the signature itself and the credentials.
func storedSignature(auth domain.Auth, pair domain.HeaderPair) string {
	switch pair.Name {
	case "Authorization":
		masked := "Credential=" + strings.TrimSpace(auth.Answer("accessKeyId")) + "/"
		return signatureOf.ReplaceAllLiteralString(signedWith.ReplaceAllLiteralString(pair.Value, masked),
			"Signature="+domain.SecretMask)
	case "X-Amz-Security-Token":
		return domain.SecretMask
	}
	return pair.Value
}

// seekable lets the signer hash, rewind and close the body; bytes.Reader alone seeks but does not close.
type seekable struct{ *bytes.Reader }

func (seekable) Close() error { return nil }

// queryTokenName is what a token carried in the query string is called. It is not the scheme's to
// choose: OAuth 2 names it, and a server reading it there looks for this word.
const queryTokenName = "access_token"

// carry puts a token where the scheme was told to carry it. It is the same credential either way,
// and some servers read it only one of the two.
func carry(auth domain.Auth, token string) domain.AuthOutput {
	if auth.OrDefault("place") == domain.PlaceQuery {
		return domain.AuthOutput{Query: []domain.HeaderPair{{Name: queryTokenName, Value: token}}}
	}
	return header("Authorization", withPrefix(auth.Answer("prefix"), token))
}

// offersOption allows only values the window offers, so an unknown algorithm is refused.
func offersOption(kind domain.AuthType, key, value string) bool {
	scheme, ok := domain.SchemeFor(kind)
	if !ok {
		return false
	}
	for _, field := range scheme.Fields {
		if field.Key != key {
			continue
		}
		if len(field.Options) == 0 {
			return true
		}
		for _, option := range field.Options {
			if option.Value == value {
				return true
			}
		}
		return false
	}
	return false
}
