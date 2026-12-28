// Package net resolves names with a DNS server that is itself found by name,
// such as another service in a Docker network.
package net

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	dnsPort         = "53"
	dnsDialTimeout  = 10 * time.Second
	hostDialTimeout = 5 * time.Second
	retryDelay      = time.Second
)

var errNotInitialized = errors.New("resolver not initialized")

// PreResolver resolves names with one DNS server. Fill the exported fields, for
// example with config.Load, and call Init before anything else.
type PreResolver struct {
	// Resolver is the DNS server: an IP address or a host name with an optional port.
	Resolver string `koanf:"resolver"`
	// BootstrapResolver is the DNS server that knows the host name of Resolver. The default is the one of Docker.
	BootstrapResolver string `koanf:"bootstrapResolver" default:"127.0.0.11:53"`
	// Startup is the time the host name of Resolver has to become resolvable.
	Startup time.Duration `koanf:"startup" default:"5s"`
	// InsecureHttp disables the verification of TLS certificates in the client of GetHttpClient.
	InsecureHttp bool `koanf:"insecureHttp" default:"false"` //nolint:revive // the name is part of the published API

	verbose     bool
	netResolver *net.Resolver
}

// Init waits until the host name of Resolver is known. It tries at least once
// and gives up after Startup. It also adds the default port to Resolver and
// BootstrapResolver. With verbose, the PreResolver reports what it does on the
// standard output.
func (r *PreResolver) Init(verbose bool) error {
	r.verbose = verbose
	r.Resolver = withPort(r.Resolver)
	r.BootstrapResolver = withPort(r.BootstrapResolver)

	host, _, err := net.SplitHostPort(r.Resolver)
	if err != nil {
		return fmt.Errorf("invalid resolver: %w", err)
	}

	bootstrap := newResolver(r.BootstrapResolver, nil)

	for deadline := time.Now().Add(r.Startup); ; time.Sleep(retryDelay) {
		_, err := lookUp(bootstrap, host)
		if err == nil {
			break
		}

		r.print("Resolver lookup failed:", err)

		if !time.Now().Before(deadline) {
			return fmt.Errorf("can't get resolver for %s: %w", r.Resolver, err)
		}
	}

	r.netResolver = newResolver(r.Resolver, bootstrap)
	r.print("Resolver initialized:", r.Resolver)

	return nil
}

// LookUp returns the addresses of domain.
func (r *PreResolver) LookUp(domain string) ([]string, error) {
	if r.netResolver == nil {
		return nil, errNotInitialized
	}

	addresses, err := lookUp(r.netResolver, domain)
	if err != nil {
		r.print("LookUp:", domain, "Error:", err)
		return nil, err
	}

	r.print("LookUp:", domain, "Result:", addresses)

	return addresses, nil
}

// GetHttpClient returns a new HTTP client that resolves host names with the
// resolver. It has no overall timeout and does not use a proxy.
func (r *PreResolver) GetHttpClient() (*http.Client, error) { //nolint:revive // the name is part of the published API
	dialer, err := r.GetDialer()
	if err != nil {
		return nil, err
	}

	return &http.Client{
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: r.InsecureHttp, //nolint:gosec // G402: the user asks for it with InsecureHttp
			},
		},
	}, nil
}

// GetDialer returns a new dialer that resolves host names with the resolver.
func (r *PreResolver) GetDialer() (*net.Dialer, error) {
	if r.netResolver == nil {
		return nil, errNotInitialized
	}

	return &net.Dialer{Timeout: hostDialTimeout, Resolver: r.netResolver}, nil
}

func (r *PreResolver) print(a ...any) {
	if r.verbose {
		fmt.Println(a...)
	}
}

// withPort adds the default port to an address that has none.
func withPort(address string) string {
	if _, _, err := net.SplitHostPort(address); err == nil {
		return address
	}

	return net.JoinHostPort(strings.Trim(address, "[]"), dnsPort)
}

func lookUp(resolver *net.Resolver, domain string) ([]string, error) {
	return resolver.LookupHost(context.Background(), domain)
}

// newResolver returns a resolver that sends all queries to address. A host name
// in it is looked up with names on every call, because the server may change its address.
func newResolver(address string, names *net.Resolver) *net.Resolver {
	dialer := &net.Dialer{Timeout: dnsDialTimeout, Resolver: names}

	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, address)
		},
	}
}
