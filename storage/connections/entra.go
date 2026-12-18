package connections

import (

	// #nosec G505 -- Entra names a certificate by its SHA-1 thumbprint in the x5t header

	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/panyam/oneauth/outbound"
	"github.com/panyam/oneauth/outbound/entra"
	"golang.org/x/oauth2"
)

const (
	// DefaultEntraAuthority is the Entra authority host for public Azure. A KindEntra or
	// KindEntraUser connection's BaseURL overrides it, for a national cloud or a test's fake.
	DefaultEntraAuthority = "https://login.microsoftonline.com"

	// GraphScope is the scope a KindEntra connection asks for: every Microsoft Graph application
	// permission an admin granted the app registration.
	GraphScope = "https://graph.microsoft.com/.default"

	// GraphUserScope is the scope a KindEntraUser refresh asks for: the Graph permissions the
	// person consented to, and a new refresh token.
	GraphUserScope = "https://graph.microsoft.com/.default offline_access"

	// GraphResource is the resource a KindEntra connection's tokens are for, unless a mount asks
	// for another through BearerCredentials.For.
	GraphResource = entra.GraphResource

	// DefaultManagedIdentityURL is the Azure Instance Metadata Service's token endpoint, which a
	// VM, a scale set or an AKS node answers for its managed identity. WithManagedIdentityURL
	// overrides it.
	DefaultManagedIdentityURL = entra.DefaultManagedIdentityURL
)

// WithManagedIdentityURL points KindEntra EntraManagedIdentity connections at another token
// endpoint than DefaultManagedIdentityURL, such as a test's fake. It belongs to the service, not
// the record, so a stored record can never send the host's identity token somewhere else.
func WithManagedIdentityURL(u string) Option {
	return func(s *Service) { s.miURL = u }
}

// WithIdentityEndpoint points KindEntra EntraManagedIdentity connections at an App Service or
// Container Apps identity endpoint, in place of IMDS. Such a host sets the endpoint in
// IDENTITY_ENDPOINT and the secret header in IDENTITY_HEADER, and the app passes both:
//
//	connections.WithIdentityEndpoint(os.Getenv("IDENTITY_ENDPOINT"), os.Getenv("IDENTITY_HEADER"))
//
// The service sends the header as X-IDENTITY-HEADER on each token request. Like
// WithManagedIdentityURL, it belongs to the service, so a stored record can't name another
// endpoint. An empty endpoint leaves IMDS in place.
func WithIdentityEndpoint(endpoint, header string) Option {
	return func(s *Service) { s.idURL, s.idHeader = endpoint, header }
}

func entraAuthority(c Connection) string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultEntraAuthority
}

// entraTokenURL is the v2 token endpoint of c's tenant.
func entraTokenURL(c Connection) string {
	return entraAuthority(c) + "/" + url.PathEscape(c.TenantID) + "/oauth2/v2.0/token"
}

// entraEndpoint is c's tenant's v2 OAuth endpoint, for an app's sign-in and for refreshes.
func entraEndpoint(c Connection) oauth2.Endpoint {
	base := entraAuthority(c) + "/" + url.PathEscape(c.TenantID) + "/oauth2/v2.0"
	return oauth2.Endpoint{AuthURL: base + "/authorize", TokenURL: base + "/token", AuthStyle: oauth2.AuthStyleInParams}
}

// EntraEndpoint returns the OAuth endpoint of c's tenant, which an app's sign-in for a
// KindEntraUser connection uses, so its tokens come from the same authority the service refreshes
// them at. c must be a KindEntraUser connection.
func EntraEndpoint(c Connection) oauth2.Endpoint { return entraEndpoint(c) }

// entraSourceOf builds a KindEntra connection's token source, signing for Graph. Secrets are read
// once here, and the service rebuilds the source when the record's sign-in fields change. The
// managed identity endpoints come from the service's options, never from the record.
func (s *Service) entraSourceOf(c Connection, secret func(field, ref string) (string, error)) (*entra.Source, error) {
	cfg := entra.Config{ClientID: c.ClientID, Resource: GraphResource}
	opts := []entra.Option{entra.WithHTTPClient(s.client)}
	if c.EntraAuth != EntraManagedIdentity {
		cfg.TenantID = c.TenantID
		cfg.Authority = entraAuthority(c)
	}
	switch c.EntraAuth {
	case EntraSecret:
		v, err := secret("key_ref", c.KeyRef)
		if err != nil {
			return nil, err
		}
		cfg.Kind, cfg.ClientSecret = entra.ClientSecret, v
	case EntraCertificate:
		keyPEM, err := secret("key_ref", c.KeyRef)
		if err != nil {
			return nil, err
		}
		certPEM, err := secret("cert_ref", c.CertRef)
		if err != nil {
			return nil, err
		}
		cfg.Kind, cfg.CertificateKeyPEM, cfg.CertificatePEM = entra.Certificate, []byte(keyPEM), []byte(certPEM)
	case EntraManagedIdentity:
		cfg.Kind = entra.ManagedIdentity
		if s.miURL != "" {
			opts = append(opts, entra.WithManagedIdentityURL(s.miURL))
		}
		if s.idURL != "" {
			opts = append(opts, entra.WithIdentityEndpoint(s.idURL, s.idHeader))
		}
	case EntraWorkloadIdentity:
		r, err := outbound.ParseSecretRef(c.KeyRef)
		if err != nil {
			return nil, fmt.Errorf("%w: key_ref", ErrInvalid)
		}
		cfg.Kind, cfg.FederatedToken = entra.WorkloadIdentity, r
	default:
		return nil, fmt.Errorf("%w: unknown entra_auth %q", ErrInvalid, c.EntraAuth)
	}
	src, err := entra.New(cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalid, c.ID, err)
	}
	return src, nil
}

func resolve(c Connection, field, ref string) (string, error) {
	r, err := outbound.ParseSecretRef(ref)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrInvalid, field)
	}
	v, err := r.Resolve()
	if err != nil {
		return "", fmt.Errorf("connections: %s: %s: %w", c.ID, field, err)
	}
	return v, nil
}

// entraUserConfig is the OAuth config oneauth refreshes a KindEntraUser person's token with: the
// tenant's token endpoint, the client ID, and the client secret at KeyRef for a confidential
// client.
func entraUserConfig(c Connection) (*oauth2.Config, error) {
	cfg := &oauth2.Config{ClientID: c.ClientID, Endpoint: entraEndpoint(c), Scopes: strings.Fields(GraphUserScope)}
	if c.KeyRef != "" {
		secret, err := resolve(c, "key_ref", c.KeyRef)
		if err != nil {
			return nil, err
		}
		cfg.ClientSecret = secret
	}
	return cfg, nil
}

// scopeOnRefresh adds GraphUserScope to each refresh-token request to tokenURL. x/oauth2 sends no
// scope on a refresh, and Entra's v2 endpoint expects one.
type scopeOnRefresh struct {
	next     http.RoundTripper
	tokenURL string
}

func (s scopeOnRefresh) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodPost || r.URL.String() != s.tokenURL || r.Body == nil {
		return s.next.RoundTrip(r)
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		return nil, err
	}
	form, err := url.ParseQuery(string(b))
	if err == nil && form.Get("grant_type") == "refresh_token" && form.Get("scope") == "" {
		form.Set("scope", GraphUserScope)
		b = []byte(form.Encode())
	}
	r2 := r.Clone(r.Context())
	r2.Body = io.NopCloser(strings.NewReader(string(b)))
	r2.ContentLength = int64(len(b))
	return s.next.RoundTrip(r2)
}

// entraUserClient is the HTTP client a KindEntraUser connection refreshes through.
func entraUserClient(base *http.Client, c Connection) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	next := base.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	out := *base
	out.Transport = scopeOnRefresh{next: next, tokenURL: entraEndpoint(c).TokenURL}
	return &out
}
